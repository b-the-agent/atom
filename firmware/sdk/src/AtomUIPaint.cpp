// The screen runtime's theme, layout and drawing. Frames are drawn in strips into a small buffer
// (about 8 KB), and only where something changed: every element's box and drawn content is
// hashed, and a frame repaints the boxes whose hash moved.

#include <algorithm>
#include <cmath>
#include <cstdio>
#include <cstring>

#include "AtomUI.h"

namespace atom {
namespace ui {

bool parseHexColor(const char* s, uint32_t& rgb);
std::string formatValue(const std::string& fmt, const DeviceValue& value);
std::string plainText(const DeviceValue& v);

namespace {

constexpr float kPi = 3.14159265f;

Color rgb565(uint32_t rgb) {
  return static_cast<Color>(((rgb >> 8) & 0xf800) | ((rgb >> 5) & 0x07e0) | ((rgb >> 3) & 0x001f));
}

Color blend(Color dst, Color src, uint8_t a) {
  if (a == 0) return dst;
  if (a == 255) return src;
  const uint32_t inv = 255 - a;
  const uint32_t r = (((src >> 11) & 0x1f) * a + ((dst >> 11) & 0x1f) * inv) / 255;
  const uint32_t g = (((src >> 5) & 0x3f) * a + ((dst >> 5) & 0x3f) * inv) / 255;
  const uint32_t b = ((src & 0x1f) * a + (dst & 0x1f) * inv) / 255;
  return static_cast<Color>((r << 11) | (g << 5) | b);
}

uint8_t luma(Color c) {
  const uint32_t r = ((c >> 11) & 0x1f) * 255 / 31;
  const uint32_t g = ((c >> 5) & 0x3f) * 255 / 63;
  const uint32_t b = (c & 0x1f) * 255 / 31;
  return static_cast<uint8_t>((r * 299 + g * 587 + b * 114) / 1000);
}

uint32_t fnv(uint32_t h, const void* data, size_t n) {
  const uint8_t* p = static_cast<const uint8_t*>(data);
  for (size_t i = 0; i < n; ++i) h = (h ^ p[i]) * 16777619u;
  return h;
}

uint32_t fnv(uint32_t h, const std::string& s) { return fnv(fnv(h, s.data(), s.size()), "\0", 1); }

template <typename T>
uint32_t fnvv(uint32_t h, T v) {
  return fnv(h, &v, sizeof(v));
}

// Next codepoint of UTF-8 text; malformed bytes read as '?'.
uint32_t nextCodepoint(const std::string& s, size_t& i) {
  const uint8_t c = static_cast<uint8_t>(s[i++]);
  if (c < 0x80) return c;
  int extra = c >= 0xf0 ? 3 : c >= 0xe0 ? 2 : c >= 0xc0 ? 1 : -1;
  if (extra < 0) return '?';
  uint32_t cp = c & (0x3f >> extra);
  while (extra-- > 0) {
    if (i >= s.size() || (static_cast<uint8_t>(s[i]) & 0xc0) != 0x80) return '?';
    cp = (cp << 6) | (static_cast<uint8_t>(s[i++]) & 0x3f);
  }
  return cp;
}

bool findGlyph(const Font* f, uint32_t cp, Glyph& out) {
  int lo = 0;
  int hi = f->count - 1;
  while (lo <= hi) {
    const int mid = (lo + hi) / 2;
    const Glyph g = readGlyph(&f->glyphs[mid]);
    if (g.codepoint == cp) {
      out = g;
      return true;
    }
    if (g.codepoint < cp) {
      lo = mid + 1;
    } else {
      hi = mid - 1;
    }
  }
  return false;
}

// The font and glyph that draw cp: the largest size only has digits, so others come from the
// next size down; anything missing everywhere draws as '?'.
const Font* glyphFor(FontId id, uint32_t cp, Glyph& g) {
  const Font* f = kFonts[static_cast<uint8_t>(id)];
  if (findGlyph(f, cp, g)) return f;
  if (id == FontId::Sans48) {
    const Font* smaller = kFonts[static_cast<uint8_t>(FontId::Sans36)];
    if (findGlyph(smaller, cp, g)) return smaller;
  }
  if (findGlyph(f, '?', g)) return f;
  return nullptr;
}

int16_t textWidth(FontId id, const std::string& s) {
  int w = 0;
  for (size_t i = 0; i < s.size();) {
    Glyph g;
    if (glyphFor(id, nextCodepoint(s, i), g)) w += g.advance;
  }
  return static_cast<int16_t>(std::min(w, 32000));
}

int16_t lineHeight(FontId id) { return kFonts[static_cast<uint8_t>(id)]->lineHeight; }

// Word-wraps s to maxW, breaking long words; the last of maxLines lines ends in "…" when cut.
std::vector<std::string> wrapText(FontId id, const std::string& s, int16_t maxW, int maxLines) {
  std::vector<std::string> lines;
  std::string line;
  auto pushLine = [&](std::string l) {
    while (!l.empty() && l.back() == ' ') l.pop_back();
    lines.push_back(std::move(l));
  };
  size_t i = 0;
  while (i <= s.size()) {
    if (i == s.size() || s[i] == '\n') {
      pushLine(line);
      line.clear();
      ++i;
      if (i > s.size()) break;
      continue;
    }
    size_t end = i;
    while (end < s.size() && s[end] != ' ' && s[end] != '\n') ++end;
    if (end < s.size() && s[end] == ' ') ++end;
    const std::string word = s.substr(i, end - i);
    if (!line.empty() && textWidth(id, line + word) > maxW) {
      pushLine(line);
      line.clear();
    }
    if (line.empty() && textWidth(id, word) > maxW && maxW > 0) {
      // A word wider than the line breaks wherever it has to.
      size_t k = 0;
      std::string part;
      while (k < word.size()) {
        size_t start = k;
        nextCodepoint(word, k);
        const std::string ch = word.substr(start, k - start);
        if (!part.empty() && textWidth(id, part + ch) > maxW) {
          pushLine(part);
          part.clear();
        }
        part += ch;
      }
      line = part;
    } else {
      line += word;
    }
    i = end;
  }
  if (lines.size() > 1 && lines.back().empty()) lines.pop_back();
  if (maxLines > 0 && static_cast<int>(lines.size()) > maxLines) {
    lines.resize(maxLines);
    std::string& last = lines.back();
    const std::string dots = "\xe2\x80\xa6";
    while (!last.empty() && textWidth(id, last + dots) > maxW) {
      size_t k = last.size() - 1;
      while (k > 0 && (static_cast<uint8_t>(last[k]) & 0xc0) == 0x80) --k;
      last.resize(k);
    }
    last += dots;
  }
  return lines;
}

int iconIndex(const char* name) {
  const char* p = kIconNames;
  for (int i = 0; i < kIconCount; ++i) {
    size_t k = 0;
    bool same = true;
    char c;
    while ((c = static_cast<char>(assetByte(reinterpret_cast<const uint8_t*>(p + k)))) != '\0') {
      if (same && name[k] != c) same = false;
      ++k;
    }
    if (same && name[k] == '\0') return i;
    p += k + 1;
  }
  return -1;
}

float clamp01(float v) { return v < 0 ? 0 : (v > 1 ? 1 : v); }

struct Dim {
  enum Mode { Auto, Px, Fill, Percent } mode = Auto;
  float value = 0;
};

Dim dimOf(JsonVariantConst v) {
  Dim d;
  if (v.is<int>() || v.is<float>()) {
    d.mode = Dim::Px;
    d.value = v.as<float>();
  } else if (v.is<const char*>()) {
    const char* s = v.as<const char*>();
    const size_t n = strlen(s);
    if (strcmp(s, "fill") == 0) {
      d.mode = Dim::Fill;
    } else if (n > 1 && s[n - 1] == '%') {
      d.mode = Dim::Percent;
      d.value = static_cast<float>(atof(s));
    }
  }
  return d;
}

struct Edges {
  int16_t t = 0, r = 0, b = 0, l = 0;
};

Edges edgesOf(JsonVariantConst v, int16_t fallback) {
  Edges e{fallback, fallback, fallback, fallback};
  if (v.is<int>()) {
    const int16_t p = v.as<int16_t>();
    e = Edges{p, p, p, p};
  } else if (v.is<JsonArrayConst>()) {
    JsonArrayConst a = v.as<JsonArrayConst>();
    if (a.size() == 2) {
      e = Edges{a[0].as<int16_t>(), a[1].as<int16_t>(), a[0].as<int16_t>(), a[1].as<int16_t>()};
    } else if (a.size() == 4) {
      e = Edges{a[0].as<int16_t>(), a[1].as<int16_t>(), a[2].as<int16_t>(), a[3].as<int16_t>()};
    }
  }
  return e;
}

}  // namespace

// ---- Surface: one strip of the frame ----

class Surface {
 public:
  Surface(uint16_t* px, Rect band, bool aa) : clip(band), px_(px), band_(band), aa_(aa) {}

  Rect clip;

  void fill(Rect r, Color c) {
    r = r.intersect(clip);
    for (int16_t y = r.y; y < r.bottom(); ++y) {
      uint16_t* row = px_ + (y - band_.y) * band_.w + (r.x - band_.x);
      for (int16_t x = 0; x < r.w; ++x) row[x] = c;
    }
  }

  void blendAt(int16_t x, int16_t y, Color c, float coverage) {
    if (!clip.contains(x, y) || coverage <= 0) return;
    uint8_t a;
    if (aa_) {
      a = static_cast<uint8_t>(clamp01(coverage) * 255.0f + 0.5f);
    } else {
      a = coverage >= 0.5f ? 255 : 0;
    }
    if (a == 0) return;
    uint16_t& p = px_[(y - band_.y) * band_.w + (x - band_.x)];
    p = blend(p, c, a);
  }

  // A rectangle with round corners of radius rad, filled, or a frame of thickness `line`.
  void roundRect(Rect r, float rad, Color c, float line = 0) {
    rad = std::min(rad, std::min(r.w, r.h) / 2.0f);
    const Rect area = r.intersect(clip);
    if (area.empty()) return;
    if (rad < 0.5f && line <= 0) {
      fill(area, c);
      return;
    }
    for (int16_t y = area.y; y < area.bottom(); ++y) {
      for (int16_t x = area.x; x < area.right(); ++x) {
        const float px = x + 0.5f;
        const float py = y + 0.5f;
        // Distance outside the rounded rectangle (negative inside).
        const float qx = std::fabs(px - (r.x + r.w / 2.0f)) - (r.w / 2.0f - rad);
        const float qy = std::fabs(py - (r.y + r.h / 2.0f)) - (r.h / 2.0f - rad);
        const float ox = std::max(qx, 0.0f);
        const float oy = std::max(qy, 0.0f);
        const float d = std::sqrt(ox * ox + oy * oy) + std::min(std::max(qx, qy), 0.0f) - rad;
        float cov = clamp01(0.5f - d);
        if (line > 0) cov = std::min(cov, clamp01(d + line + 0.5f));
        if (cov >= 0.999f) {
          px_[(y - band_.y) * band_.w + (x - band_.x)] = c;
        } else {
          blendAt(x, y, c, cov);
        }
      }
    }
  }

  void circle(float cx, float cy, float rad, Color c) {
    const Rect box{static_cast<int16_t>(std::floor(cx - rad - 1)),
                   static_cast<int16_t>(std::floor(cy - rad - 1)),
                   static_cast<int16_t>(rad * 2 + 3), static_cast<int16_t>(rad * 2 + 3)};
    const Rect area = box.intersect(clip);
    for (int16_t y = area.y; y < area.bottom(); ++y) {
      for (int16_t x = area.x; x < area.right(); ++x) {
        const float d = std::hypot(x + 0.5f - cx, y + 0.5f - cy);
        blendAt(x, y, c, rad - d + 0.5f);
      }
    }
  }

  // An arc of a ring from angle a0 to a1 (radians, clockwise from 3 o'clock) with round ends.
  void arc(float cx, float cy, float rad, float thick, float a0, float a1, Color c) {
    if (a1 <= a0) return;
    const float outer = rad + thick / 2;
    const Rect box{static_cast<int16_t>(std::floor(cx - outer - 1)),
                   static_cast<int16_t>(std::floor(cy - outer - 1)),
                   static_cast<int16_t>(outer * 2 + 3), static_cast<int16_t>(outer * 2 + 3)};
    const Rect area = box.intersect(clip);
    const float e0x = cx + rad * std::cos(a0);
    const float e0y = cy + rad * std::sin(a0);
    const float e1x = cx + rad * std::cos(a1);
    const float e1y = cy + rad * std::sin(a1);
    for (int16_t y = area.y; y < area.bottom(); ++y) {
      for (int16_t x = area.x; x < area.right(); ++x) {
        const float px = x + 0.5f - cx;
        const float py = y + 0.5f - cy;
        float ang = std::atan2(py, px);
        while (ang < a0) ang += 2 * kPi;
        float cov = 0;
        if (ang <= a1) cov = thick / 2 - std::fabs(std::hypot(px, py) - rad) + 0.5f;
        const float cap0 = thick / 2 - std::hypot(x + 0.5f - e0x, y + 0.5f - e0y) + 0.5f;
        const float cap1 = thick / 2 - std::hypot(x + 0.5f - e1x, y + 0.5f - e1y) + 0.5f;
        blendAt(x, y, c, std::max(cov, std::max(cap0, cap1)));
      }
    }
  }

  void line(float x0, float y0, float x1, float y1, float width, Color c) {
    const float half = width / 2;
    const Rect box{static_cast<int16_t>(std::floor(std::min(x0, x1) - half - 1)),
                   static_cast<int16_t>(std::floor(std::min(y0, y1) - half - 1)),
                   static_cast<int16_t>(std::fabs(x1 - x0) + width + 3),
                   static_cast<int16_t>(std::fabs(y1 - y0) + width + 3)};
    const Rect area = box.intersect(clip);
    const float dx = x1 - x0;
    const float dy = y1 - y0;
    const float len2 = dx * dx + dy * dy;
    for (int16_t y = area.y; y < area.bottom(); ++y) {
      for (int16_t x = area.x; x < area.right(); ++x) {
        const float px = x + 0.5f - x0;
        const float py = y + 0.5f - y0;
        const float t = len2 > 0 ? clamp01((px * dx + py * dy) / len2) : 0;
        const float d = std::hypot(px - t * dx, py - t * dy);
        blendAt(x, y, c, half - d + 0.5f);
      }
    }
  }

  // A coverage map: 4 bits a pixel (two a byte) or 1 bit a pixel, rows byte-aligned. `scale`
  // draws it at size dw x dh by sampling.
  void mask(int16_t x, int16_t y, uint16_t w, uint16_t h, const uint8_t* data, uint8_t bpp, Color c,
            uint16_t dw = 0, uint16_t dh = 0) {
    if (dw == 0) dw = w;
    if (dh == 0) dh = h;
    const Rect area = Rect{x, y, static_cast<int16_t>(dw), static_cast<int16_t>(dh)}.intersect(clip);
    const uint16_t rowBytes = bpp == 4 ? (w + 1) / 2 : (w + 7) / 8;
    auto at = [&](uint16_t sx, uint16_t sy) -> uint16_t {
      if (bpp == 4) {
        const uint8_t b = assetByte(data + sy * rowBytes + sx / 2);
        return static_cast<uint16_t>(((sx & 1) ? (b & 0x0f) : (b >> 4)) * 17);
      }
      return (assetByte(data + sy * rowBytes + sx / 8) & (0x80 >> (sx & 7))) ? 255 : 0;
    };
    for (int16_t py = area.y; py < area.bottom(); ++py) {
      const uint16_t sy0 = static_cast<uint16_t>((py - y) * h / dh);
      const uint16_t sy1 = std::max<uint16_t>(sy0 + 1, static_cast<uint16_t>((py - y + 1) * h / dh));
      for (int16_t px = area.x; px < area.right(); ++px) {
        const uint16_t sx0 = static_cast<uint16_t>((px - x) * w / dw);
        const uint16_t sx1 = std::max<uint16_t>(sx0 + 1, static_cast<uint16_t>((px - x + 1) * w / dw));
        // Shrinking averages the source pixels under each target pixel.
        uint32_t sum = 0;
        for (uint16_t sy = sy0; sy < sy1 && sy < h; ++sy) {
          for (uint16_t sx = sx0; sx < sx1 && sx < w; ++sx) sum += at(sx, sy);
        }
        const uint32_t a = sum / ((sy1 - sy0) * (sx1 - sx0));
        if (a) blendAt(px, py, c, a / 255.0f);
      }
    }
  }

  // RGB565 pixels (little-endian bytes), or 1-bit pixels where set is white.
  void image(int16_t x, int16_t y, uint16_t w, uint16_t h, const uint8_t* data, bool mono) {
    const Rect area = Rect{x, y, static_cast<int16_t>(w), static_cast<int16_t>(h)}.intersect(clip);
    for (int16_t py = area.y; py < area.bottom(); ++py) {
      for (int16_t px = area.x; px < area.right(); ++px) {
        const size_t sx = px - x;
        const size_t sy = py - y;
        Color c;
        if (mono) {
          const uint8_t b = data[sy * ((w + 7) / 8) + sx / 8];
          c = (b & (0x80 >> (sx & 7))) ? 0xffff : 0x0000;
        } else {
          const size_t k = (sy * w + sx) * 2;
          c = static_cast<Color>(data[k] | (data[k + 1] << 8));
        }
        px_[(py - band_.y) * band_.w + (px - band_.x)] = c;
      }
    }
  }

  // Draws s with its baseline at y.
  int16_t text(FontId id, int16_t x, int16_t y, const std::string& s, Color c) {
    for (size_t i = 0; i < s.size();) {
      Glyph g;
      const Font* f = glyphFor(id, nextCodepoint(s, i), g);
      if (!f) continue;
      if (g.width && x + g.x < clip.right() && x + g.x + g.width > clip.x) {
        mask(x + g.x, y + g.y, g.width, g.height, f->bitmap + g.offset, f->bpp, c);
      }
      x += g.advance;
    }
    return x;
  }

 private:
  uint16_t* px_;
  Rect band_;
  bool aa_;
};

// ---- Theme ----

void Screen::makeTheme() {
  Theme t{};
  const uint16_t minDim = std::min(info_.width ? info_.width : 320, info_.height ? info_.height : 240);
  JsonObjectConst spec = doc_["theme"];
  const char* fontPref = spec["font"] | "";
  t.mono = info_.depth == 1;
  t.pixel = t.mono || minDim <= 64 || strcmp(fontPref, "pixel") == 0;
  if (strcmp(fontPref, "sans") == 0 && !t.mono) t.pixel = false;

  if (t.mono) {
    t.bg = t.surface = t.raised = 0x0000;
    t.line = t.fg = t.muted = t.subtle = t.accent = t.signal = t.warn = t.danger = 0xffff;
    t.accentFg = 0x0000;
  } else {
    t.bg = rgb565(0x0b0b0c);
    t.surface = rgb565(0x18181b);
    t.raised = rgb565(0x26262a);
    t.line = rgb565(0x34343a);
    t.fg = rgb565(0xf3f3f3);
    t.muted = rgb565(0xa8a8ad);
    t.subtle = rgb565(0x76767c);
    t.accent = rgb565(0xffffff);
    t.accentFg = rgb565(0x0b0b0c);
    t.signal = rgb565(0x3ddc84);
    t.warn = rgb565(0xf0c24b);
    t.danger = rgb565(0xff6b6b);
  }

  if (t.pixel) {
    const FontId tiny[7] = {FontId::Pixel8, FontId::Pixel8, FontId::Pixel8, FontId::Pixel12,
                            FontId::Pixel16, FontId::Pixel24, FontId::Pixel24};
    const FontId small[7] = {FontId::Pixel8, FontId::Pixel8, FontId::Pixel12, FontId::Pixel16,
                             FontId::Pixel24, FontId::Pixel32, FontId::Pixel32};
    const FontId normal[7] = {FontId::Pixel8, FontId::Pixel12, FontId::Pixel16, FontId::Pixel24,
                              FontId::Pixel32, FontId::Pixel32, FontId::Pixel32};
    memcpy(t.fonts, minDim <= 32 ? tiny : (minDim <= 64 ? small : normal), sizeof(t.fonts));
    t.radius = t.mono ? 2 : 1;
    t.pad = minDim <= 32 ? 0 : 2;
    t.gap = minDim <= 32 ? 1 : 2;
    t.control = static_cast<uint8_t>(lineHeight(t.fonts[2]) + (minDim <= 32 ? 0 : 4));
  } else {
    const FontId sans[7] = {FontId::Sans11, FontId::Sans13, FontId::Sans16, FontId::Sans20,
                            FontId::Sans26, FontId::Sans36, FontId::Sans48};
    memcpy(t.fonts, sans, sizeof(t.fonts));
    const bool roomy = minDim >= 200;
    t.radius = roomy ? 8 : 6;
    t.pad = roomy ? 12 : 8;
    t.gap = roomy ? 8 : 6;
    t.control = info_.touch ? (roomy ? 40 : 34) : 30;
  }

  struct Slot {
    const char* key;
    Color* color;
  };
  const Slot slots[] = {{"bg", &t.bg},         {"surface", &t.surface}, {"raised", &t.raised},
                        {"line", &t.line},     {"fg", &t.fg},           {"muted", &t.muted},
                        {"subtle", &t.subtle}, {"accent", &t.accent},   {"accent_fg", &t.accentFg},
                        {"signal", &t.signal}, {"warn", &t.warn},       {"danger", &t.danger}};
  for (const Slot& s : slots) {
    uint32_t rgb = 0;
    if (!t.mono && parseHexColor(spec[s.key] | "", rgb)) *s.color = rgb565(rgb);
  }
  if (spec["radius"].is<int>()) t.radius = spec["radius"].as<uint8_t>();
  if (spec["padding"].is<int>()) t.pad = spec["padding"].as<uint8_t>();
  if (spec["gap"].is<int>()) t.gap = spec["gap"].as<uint8_t>();
  if (spec["brightness"].is<int>()) t.brightness = spec["brightness"].as<uint8_t>();
  const bool brightnessChanged = t.brightness != theme_.brightness;
  theme_ = t;
  if (begun_ && brightnessChanged) display_.brightness(theme_.brightness);
}

Color Screen::color(JsonVariantConst v, Color fallback) const {
  const std::string name = v.isNull() ? "" : text(v);
  if (name.empty()) return fallback;
  struct Token {
    const char* name;
    Color value;
  };
  const Token tokens[] = {
      {"bg", theme_.bg},         {"surface", theme_.surface}, {"raised", theme_.raised},
      {"line", theme_.line},     {"fg", theme_.fg},           {"muted", theme_.muted},
      {"subtle", theme_.subtle}, {"accent", theme_.accent},   {"accent_fg", theme_.accentFg},
      {"signal", theme_.signal}, {"warn", theme_.warn},       {"danger", theme_.danger},
  };
  for (const Token& t : tokens) {
    if (name == t.name) return t.value;
  }
  struct Named {
    const char* name;
    uint32_t rgb;
  };
  const Named named[] = {{"white", 0xffffff}, {"black", 0x000000}, {"red", 0xef4444},
                         {"orange", 0xf97316}, {"amber", 0xf59e0b}, {"yellow", 0xeab308},
                         {"green", 0x22c55e},  {"teal", 0x14b8a6},  {"cyan", 0x22d3ee},
                         {"blue", 0x3b82f6},   {"indigo", 0x6366f1}, {"purple", 0xa855f7},
                         {"pink", 0xec4899},   {"gray", 0x8b8b90}};
  uint32_t rgb = 0;
  bool found = parseHexColor(name.c_str(), rgb);
  for (const Named& n : named) {
    if (!found && name == n.name) {
      rgb = n.rgb;
      found = true;
    }
  }
  if (!found) return fallback;
  const Color c = rgb565(rgb);
  if (theme_.mono) return luma(c) >= 96 ? 0xffff : 0x0000;
  return c;
}

FontId Screen::font(JsonVariantConst size, FontId fallback) const {
  if (size.is<int>() || size.is<float>()) {
    // A pixel size picks the largest font of this display's family no taller than it.
    const float px = size.as<float>();
    FontId best = theme_.fonts[0];
    for (FontId id : theme_.fonts) {
      if (lineHeight(id) <= px * 1.35f) best = id;
    }
    return best;
  }
  const char* names[7] = {"xs", "sm", "md", "lg", "xl", "xxl", "huge"};
  const char* s = size | "";
  for (int i = 0; i < 7; ++i) {
    if (strcmp(s, names[i]) == 0) return theme_.fonts[i];
  }
  return fallback;
}

// ---- Layout ----

namespace {

// Icons on pixel screens match the body text: 8 px beside 5x8 text, 12 beside 6x12, 16 beside 8x16.
int16_t pixelIcon(const Theme& t) {
  const int16_t lh = lineHeight(t.fonts[2]);
  return lh <= 8 ? 8 : (lh <= 12 ? 12 : 16);
}

int16_t iconPx(const Theme& t, JsonVariantConst v, int16_t fallback) {
  if (v.is<int>()) return std::max<int16_t>(6, v.as<int16_t>());
  const char* s = v | "";
  const int16_t base = t.pixel ? pixelIcon(t) : 16;
  if (strcmp(s, "sm") == 0) return base;
  if (strcmp(s, "md") == 0) return static_cast<int16_t>(base * 3 / 2);
  if (strcmp(s, "lg") == 0) return static_cast<int16_t>(base * 2);
  if (strcmp(s, "xl") == 0) return static_cast<int16_t>(base * 3);
  return fallback;
}

}  // namespace

Rect Screen::inner(int16_t i, Rect box) const {
  const Node& n = nodes_[i];
  int16_t fallback = 0;
  if (strcmp(n.props["variant"] | "", "card") == 0) fallback = theme_.pad;
  const Edges e = edgesOf(n.props["padding"], fallback);
  return Rect{static_cast<int16_t>(box.x + e.l), static_cast<int16_t>(box.y + e.t),
              static_cast<int16_t>(std::max(0, box.w - e.l - e.r)),
              static_cast<int16_t>(std::max(0, box.h - e.t - e.b))};
}

Rect Screen::sliderTrack(int16_t i) const {
  const Node& n = nodes_[i];
  const int16_t knob = theme_.pixel ? 3 : 10;
  const Rect b = n.box;
  const int16_t labelH = n.props["label"].isNull() ? 0 : lineHeight(theme_.fonts[1]) + 2;
  const int16_t y = b.y + labelH + (b.h - labelH) / 2;
  return Rect{static_cast<int16_t>(b.x + knob), y, static_cast<int16_t>(std::max(0, b.w - 2 * knob)), 1};
}

Screen::Size Screen::measure(int16_t i, int16_t maxW, int16_t maxH) {
  Node& n = nodes_[i];
  JsonObjectConst p = n.props;
  const Dim dw = dimOf(p["width"]);
  const Dim dh = dimOf(p["height"]);
  int16_t fixedW = -1;
  int16_t fixedH = -1;
  if (dw.mode == Dim::Px) fixedW = static_cast<int16_t>(dw.value);
  if (dw.mode == Dim::Percent) fixedW = static_cast<int16_t>(maxW * dw.value / 100);
  if (dh.mode == Dim::Px) fixedH = static_cast<int16_t>(dh.value);
  if (dh.mode == Dim::Percent) fixedH = static_cast<int16_t>(maxH * dh.value / 100);
  if (fixedW >= 0) maxW = fixedW;
  if (fixedH >= 0) maxH = fixedH;

  const FontId md = theme_.fonts[2];
  const FontId sm = theme_.fonts[1];
  const int16_t lhMd = lineHeight(md);
  const int16_t lhSm = lineHeight(sm);
  Size s{0, 0};
  const Edges e = edgesOf(p["padding"], strcmp(p["variant"] | "", "card") == 0 ? theme_.pad : 0);
  const int16_t innerW = static_cast<int16_t>(std::max(0, maxW - e.l - e.r));
  const int16_t innerH = static_cast<int16_t>(std::max(0, maxH - e.t - e.b));

  auto visibleChildren = [&]() {
    std::vector<int16_t> out;
    for (int16_t c : nodes_[i].children) {
      if (nodes_[c].visible) out.push_back(c);
    }
    return out;
  };

  switch (n.kind) {
    case Kind::Column:
    case Kind::Generative:
    case Kind::Slot:
    case Kind::Unknown: {
      const std::vector<int16_t> kids = visibleChildren();
      const int16_t gap = p["gap"] | theme_.gap;
      int w = 0;
      int h = 0;
      for (int16_t c : kids) {
        const Size cs = measure(c, innerW, innerH);
        w = std::max<int>(w, cs.w);
        h += cs.h;
      }
      if (!kids.empty()) h += gap * (static_cast<int>(kids.size()) - 1);
      if (kids.empty() && n.kind == Kind::Generative) {
        const std::string ph = text(p["placeholder"]);
        if (!ph.empty()) {
          const auto lines = wrapText(sm, ph, innerW, 3);
          h = static_cast<int>(lines.size()) * lhSm;
          for (const auto& l : lines) w = std::max<int>(w, textWidth(sm, l));
        }
        const bool busy = strcmp(text(p["status"]).c_str(), "thinking") == 0 || awaiting_ == n.key;
        if (busy) h += theme_.pixel ? 10 : 28;
      }
      s = Size{static_cast<int16_t>(std::min(w, 32000)), static_cast<int16_t>(std::min(h, 32000))};
      break;
    }
    case Kind::Row: {
      const std::vector<int16_t> kids = visibleChildren();
      const int16_t gap = p["gap"] | theme_.gap;
      int w = 0;
      int h = 0;
      for (int16_t c : kids) {
        const Size cs = measure(c, innerW, innerH);
        w += cs.w;
        h = std::max<int>(h, cs.h);
      }
      if (!kids.empty()) w += gap * (static_cast<int>(kids.size()) - 1);
      s = Size{static_cast<int16_t>(std::min(w, 32000)), static_cast<int16_t>(h)};
      break;
    }
    case Kind::Grid: {
      const std::vector<int16_t> kids = visibleChildren();
      const int cols = std::max(1, p["columns"] | 2);
      const int16_t gap = p["gap"] | theme_.gap;
      const int16_t cellW = static_cast<int16_t>((innerW - gap * (cols - 1)) / cols);
      int h = 0;
      int rowH = 0;
      for (size_t k = 0; k < kids.size(); ++k) {
        rowH = std::max<int>(rowH, measure(kids[k], cellW, innerH).h);
        if ((k + 1) % cols == 0 || k + 1 == kids.size()) {
          h += rowH + (h > 0 ? gap : 0);
          rowH = 0;
        }
      }
      s = Size{innerW, static_cast<int16_t>(h)};
      break;
    }
    case Kind::Stack:
    case Kind::Pages: {
      int w = 0;
      int h = 0;
      for (int16_t c : visibleChildren()) {
        const Size cs = measure(c, innerW, innerH);
        w = std::max<int>(w, cs.w);
        h = std::max<int>(h, cs.h);
      }
      s = Size{static_cast<int16_t>(w), static_cast<int16_t>(h)};
      break;
    }
    case Kind::Text: {
      const FontId f = font(p["size"], md);
      const std::string str = text(p["text"]);
      if ((p["wrap"] | true) && !(p["scroll"] | false)) {
        const auto lines = wrapText(f, str, innerW, p["lines"] | 0);
        int w = 0;
        for (const auto& l : lines) w = std::max<int>(w, textWidth(f, l));
        s = Size{static_cast<int16_t>(w), static_cast<int16_t>(lines.size() * lineHeight(f))};
      } else {
        s = Size{std::min(textWidth(f, str), innerW), lineHeight(f)};
      }
      break;
    }
    case Kind::Icon: {
      const int16_t px = iconPx(theme_, p["size"], theme_.pixel ? pixelIcon(theme_) : 24);
      s = Size{px, px};
      break;
    }
    case Kind::Image:
      s = Size{static_cast<int16_t>(fixedW >= 0 ? fixedW : std::min<int16_t>(64, innerW)),
               static_cast<int16_t>(fixedH >= 0 ? fixedH : 64)};
      break;
    case Kind::Stat: {
      const FontId vf = font(p["size"], theme_.fonts[4]);
      const std::string value = text(p["value"]);
      const std::string unit = text(p["unit"]);
      const std::string label = text(p["label"]);
      int w = textWidth(vf, value) + (unit.empty() ? 0 : 3 + textWidth(sm, unit));
      int h = lineHeight(vf);
      if (!label.empty()) {
        w = std::max<int>(w, textWidth(sm, label));
        h += lhSm;
      }
      if (!p["icon"].isNull()) w += iconPx(theme_, p["icon_size"], theme_.pixel ? pixelIcon(theme_) : 24) + theme_.gap;
      s = Size{static_cast<int16_t>(w), static_cast<int16_t>(h)};
      break;
    }
    case Kind::Progress: {
      int16_t h = p["thickness"] | (theme_.pixel ? 3 : 8);
      if (!p["label"].isNull()) h += lhSm + 4;
      s = Size{innerW, h};
      break;
    }
    case Kind::Gauge: {
      const int16_t side = p["size"].is<int>()
                               ? p["size"].as<int16_t>()
                               : static_cast<int16_t>(std::min<int>(std::min(innerW, innerH > 0 ? innerH : innerW), theme_.pixel ? 48 : 140));
      s = Size{side, side};
      break;
    }
    case Kind::Sparkline:
      s = Size{innerW, static_cast<int16_t>(p["thickness"].isNull() ? (theme_.pixel ? 12 : 48) : 48)};
      break;
    case Kind::Divider: {
      const bool vertical = n.parent >= 0 && nodes_[n.parent].kind == Kind::Row;
      s = vertical ? Size{1, innerH} : Size{innerW, 1};
      break;
    }
    case Kind::Spacer: {
      const int16_t size = p["size"] | 0;
      s = Size{size, size};
      break;
    }
    case Kind::Badge: {
      const std::string label = text(p["text"]);
      s = Size{static_cast<int16_t>(textWidth(sm, label) + (theme_.pixel ? 4 : 14)),
               static_cast<int16_t>(lhSm + (theme_.pixel ? 2 : 6))};
      break;
    }
    case Kind::Button: {
      const FontId f = font(p["size"], md);
      const std::string label = text(p["label"]);
      const int16_t icon = p["icon"].isNull() ? 0 : iconPx(theme_, p["icon_size"], theme_.pixel ? pixelIcon(theme_) : 20);
      int w = textWidth(f, label) + icon + (icon && !label.empty() ? 6 : 0);
      w += theme_.pixel ? 6 : 2 * theme_.pad + 4;
      const int16_t h = std::max<int16_t>(theme_.control, lineHeight(f) + (theme_.pixel ? 2 : 8));
      s = Size{static_cast<int16_t>(std::min<int>(w, innerW)), h};
      break;
    }
    case Kind::Toggle: {
      const std::string label = text(p["label"]);
      const int16_t trackH = theme_.pixel ? std::max<int16_t>(6, lhMd - 4) : 24;
      int w = trackH * 2 - (theme_.pixel ? 0 : 4);
      if (!label.empty()) w += theme_.gap + textWidth(md, label);
      const int16_t h = std::max<int16_t>(info_.touch ? theme_.control : trackH + 2, lhMd);
      s = Size{static_cast<int16_t>(label.empty() ? w : std::max<int>(w, innerW)), h};
      break;
    }
    case Kind::Slider: {
      const int16_t labelH = p["label"].isNull() ? 0 : lhSm + 2;
      s = Size{innerW, static_cast<int16_t>(labelH + (theme_.pixel ? 7 : (info_.touch ? 32 : 22)))};
      break;
    }
    case Kind::Stepper: {
      const std::string value = text(p["value"]);
      const int16_t btn = theme_.pixel ? lhMd : theme_.control;
      int w = 2 * btn + std::max<int>(textWidth(md, value), textWidth(md, "000")) + 2 * theme_.gap;
      if (!p["label"].isNull()) w = std::max<int>(w + theme_.gap + textWidth(md, text(p["label"])), innerW);
      s = Size{static_cast<int16_t>(w), btn};
      break;
    }
    case Kind::Segmented:
      s = Size{innerW, static_cast<int16_t>(theme_.pixel ? lhMd + 2 : theme_.control - 4)};
      break;
  }

  if (n.kind != Kind::Divider && n.kind != Kind::Spacer) {
    s.w = static_cast<int16_t>(s.w + e.l + e.r);
    s.h = static_cast<int16_t>(s.h + e.t + e.b);
  }
  if (fixedW >= 0) s.w = fixedW;
  if (fixedH >= 0) s.h = fixedH;
  if (dw.mode == Dim::Fill) s.w = maxW;
  return s;
}

void Screen::place(int16_t i, Rect box) {
  nodes_[i].box = box;
  placeChildren(i, inner(i, box));
}

void Screen::placeChildren(int16_t i, Rect in) {
  const Node n = nodes_[i];  // copy: children's measure() reads nodes_ freely
  JsonObjectConst p = n.props;
  std::vector<int16_t> kids;
  for (int16_t c : n.children) {
    if (nodes_[c].visible) kids.push_back(c);
  }
  if (kids.empty()) return;
  const int16_t gap = p["gap"] | theme_.gap;
  const std::string align = p["align"] | "";
  const std::string justify = p["justify"] | "start";

  auto growOf = [&](int16_t c, bool vertical) -> float {
    JsonObjectConst cp = nodes_[c].props;
    if (cp["grow"].is<float>() || cp["grow"].is<int>()) return cp["grow"].as<float>();
    if (dimOf(vertical ? cp["height"] : cp["width"]).mode == Dim::Fill) return 1;
    if (nodes_[c].kind == Kind::Spacer && cp["size"].isNull()) return 1;
    return 0;
  };

  switch (n.kind) {
    case Kind::Row:
    case Kind::Column:
    case Kind::Generative:
    case Kind::Slot:
    case Kind::Unknown: {
      const bool vertical = n.kind != Kind::Row;
      const int16_t mainSize = vertical ? in.h : in.w;
      const int16_t crossSize = vertical ? in.w : in.h;
      std::vector<Size> sizes(kids.size());
      std::vector<float> grows(kids.size());
      int used = gap * (static_cast<int>(kids.size()) - 1);
      float growTotal = 0;
      for (size_t k = 0; k < kids.size(); ++k) {
        grows[k] = growOf(kids[k], vertical);
        growTotal += grows[k];
        if (grows[k] > 0 && vertical) {
          sizes[k] = Size{0, 0};
          continue;
        }
        sizes[k] = measure(kids[k], in.w, in.h);
        if (grows[k] == 0) used += vertical ? sizes[k].h : sizes[k].w;
      }
      if (!vertical && growTotal > 0) {
        // Growing children in a row share what is left, and text wraps in that width.
        for (size_t k = 0; k < kids.size(); ++k) {
          if (grows[k] > 0) sizes[k].w = 0;
        }
      }
      const int free = mainSize - used;
      float pos = vertical ? in.y : in.x;
      float spacing = gap;
      if (growTotal == 0 && free > 0) {
        if (justify == "center") pos += free / 2.0f;
        if (justify == "end") pos += free;
        if (justify == "between" && kids.size() > 1) spacing += free / static_cast<float>(kids.size() - 1);
        if (justify == "around") {
          spacing += free / static_cast<float>(kids.size());
          pos += free / (2.0f * kids.size());
        }
      }
      const std::string crossAlign = align.empty() ? (vertical ? "stretch" : "center") : align;
      for (size_t k = 0; k < kids.size(); ++k) {
        int16_t mainLen;
        if (grows[k] > 0) {
          mainLen = static_cast<int16_t>(std::max(0.0f, free * grows[k] / growTotal));
        } else {
          mainLen = vertical ? sizes[k].h : sizes[k].w;
        }
        int16_t crossLen = vertical ? sizes[k].w : sizes[k].h;
        if (!vertical && grows[k] > 0) crossLen = measure(kids[k], mainLen, in.h).h;
        const Dim crossDim = dimOf(vertical ? nodes_[kids[k]].props["width"] : nodes_[kids[k]].props["height"]);
        if ((crossAlign == "stretch" && crossDim.mode == Dim::Auto) || crossDim.mode == Dim::Fill) {
          crossLen = crossSize;
        }
        crossLen = std::min(crossLen, crossSize);
        int16_t crossPos = vertical ? in.x : in.y;
        if (crossAlign == "center") crossPos += (crossSize - crossLen) / 2;
        if (crossAlign == "end") crossPos += crossSize - crossLen;
        const int16_t mainPos = static_cast<int16_t>(std::lround(pos));
        place(kids[k], vertical ? Rect{crossPos, mainPos, crossLen, mainLen}
                                : Rect{mainPos, crossPos, mainLen, crossLen});
        pos += mainLen + spacing;
      }
      break;
    }
    case Kind::Grid: {
      const int cols = std::max(1, p["columns"] | 2);
      const int16_t cellW = static_cast<int16_t>((in.w - gap * (cols - 1)) / cols);
      const int rows = static_cast<int>((kids.size() + cols - 1) / cols);
      std::vector<int16_t> rowH(rows, 0);
      for (size_t k = 0; k < kids.size(); ++k) {
        rowH[k / cols] = std::max(rowH[k / cols], measure(kids[k], cellW, in.h).h);
      }
      // A grid with a set height (or "fill") spreads its rows over it, like a keypad.
      const Dim gh = dimOf(p["height"]);
      const bool sized = gh.mode != Dim::Auto || (p["grow"] | 0.0f) > 0;
      if (sized && rows > 0) {
        const int16_t even = static_cast<int16_t>((in.h - gap * (rows - 1)) / rows);
        for (int16_t& h : rowH) h = std::max(h, even);
      }
      int16_t y = in.y;
      for (int r = 0; r < rows; ++r) {
        for (int c = 0; c < cols; ++c) {
          const size_t k = static_cast<size_t>(r * cols + c);
          if (k >= kids.size()) break;
          place(kids[k], Rect{static_cast<int16_t>(in.x + c * (cellW + gap)), y, cellW, rowH[r]});
        }
        y = static_cast<int16_t>(y + rowH[r] + gap);
      }
      break;
    }
    case Kind::Stack:
    case Kind::Pages:
      for (int16_t c : kids) {
        const std::string placeAt = nodes_[c].props["place"] | "fill";
        if (placeAt == "fill") {
          place(c, in);
          continue;
        }
        const Size cs = measure(c, in.w, in.h);
        int16_t x = in.x + (in.w - cs.w) / 2;
        int16_t y = in.y + (in.h - cs.h) / 2;
        if (placeAt.find("left") != std::string::npos) x = in.x;
        if (placeAt.find("right") != std::string::npos) x = in.x + in.w - cs.w;
        if (placeAt.find("top") != std::string::npos) y = in.y;
        if (placeAt.find("bottom") != std::string::npos) y = in.y + in.h - cs.h;
        place(c, Rect{x, y, cs.w, cs.h});
      }
      break;
    default:
      for (int16_t c : kids) place(c, in);
      break;
  }
}

bool Screen::animated(int16_t i) const {
  const Node& n = nodes_[i];
  if (!n.visible) return false;
  if (n.kind == Kind::Generative) {
    return awaiting_ == n.key || text(n.props["status"]) == "thinking";
  }
  if (n.kind == Kind::Text && (n.props["scroll"] | false)) {
    return textWidth(font(n.props["size"], theme_.fonts[2]), text(n.props["text"])) > n.box.w;
  }
  return false;
}

void Screen::layoutNow(uint32_t nowMs) {
  nowMs_ = nowMs;
  if (dirtySpec_) {
    rebuild();
    dirtySpec_ = false;
  }
  if (nodes_.empty()) return;
  for (size_t i = 0; i < nodes_.size(); ++i) {
    Node& n = nodes_[i];
    n.box = Rect{};
    n.visible = n.el["visible"].isNull() || truthy(n.el["visible"]);
    if (n.parent >= 0) {
      const Node& parent = nodes_[n.parent];
      if (!parent.visible) n.visible = false;
      if (parent.kind == Kind::Pages && n.visible) {
        const std::string active = text(parent.props["active"]);
        const std::string own = n.key.substr(n.key.rfind('/') == std::string::npos ? 0 : n.key.rfind('/') + 1);
        size_t index = 0;
        for (size_t k = 0; k < parent.children.size(); ++k) {
          if (parent.children[k] == static_cast<int16_t>(i)) index = k;
        }
        n.visible = active.empty() ? index == 0 : (active == own || active == std::to_string(index));
      }
    }
    if (n.kind == Kind::Sparkline && n.visible && !n.props["data"].is<JsonArrayConst>()) {
      Series& s = series_[n.key];
      const uint32_t every = n.props["interval"] | 1000;
      if (!s.started || nowMs - s.lastMs >= every) {
        const double v = number(n.props["value"], NAN);
        if (std::isfinite(v)) {
          s.points.push_back(static_cast<float>(v));
          const size_t cap = std::max(2, std::min(240, n.props["points"] | 60));
          if (s.points.size() > cap) s.points.erase(s.points.begin(), s.points.end() - cap);
        }
        s.lastMs = nowMs;
        s.started = true;
      }
    }
  }
  place(0, Rect{0, 0, static_cast<int16_t>(info_.width), static_cast<int16_t>(info_.height)});
  for (size_t i = 0; i < nodes_.size(); ++i) {
    nodes_[i].hash = hashNode(static_cast<int16_t>(i));
    if (nodes_[i].kind == Kind::Image && nodes_[i].visible) requestImage(static_cast<int16_t>(i));
  }
}

bool Screen::elementBox(const std::string& key, Rect& out) const {
  const int16_t i = find(key);
  if (i < 0 || !nodes_[i].visible) return false;
  out = nodes_[i].box;
  return true;
}

uint32_t Screen::hashNode(int16_t i) const {
  const Node& n = nodes_[i];
  uint32_t h = 2166136261u;
  h = fnvv(h, n.kind);
  h = fnvv(h, n.box);
  h = fnvv(h, n.visible);
  h = fnvv(h, static_cast<uint8_t>((i == pressed_) | ((i == focus_) << 1) | (editing_ << 2)));
  if (i == pressed_ && dragging_) h = fnvv(h, dragValue_);
  if (animated(i)) h = fnvv(h, animFrame_);
  if (n.kind == Kind::Generative) h = fnvv(h, awaiting_ == n.key);
  for (JsonPairConst kv : n.props) {
    h = fnv(h, kv.key().c_str(), strlen(kv.key().c_str()));
    JsonVariantConst v = kv.value();
    h = fnv(h, (v.is<JsonObjectConst>() && (!v["$state"].isNull() || !v["$bind"].isNull()))
                   ? resolve(v).toJson()
                   : toJson(v));
  }
  if (n.kind == Kind::Sparkline) {
    auto it = series_.find(n.key);
    if (it != series_.end() && !it->second.points.empty()) {
      h = fnvv(h, it->second.points.size());
      h = fnvv(h, it->second.points.back());
    }
  }
  if (n.kind == Kind::Image) {
    const std::string key = std::string(n.props["src"] | "") + "@" + std::to_string(n.box.w) + "x" +
                            std::to_string(n.box.h);
    h = fnvv(h, images_.count(key) > 0);
  }
  return h;
}

std::string Screen::inspect() const {
  JsonDocument doc;
  doc["revision"] = revision_;
  JsonObject boxes = doc["boxes"].to<JsonObject>();
  JsonArray warnings = doc["warnings"].to<JsonArray>();
  for (const std::string& w : buildWarnings_) warnings.add(w);
  const Rect screen{0, 0, static_cast<int16_t>(info_.width), static_cast<int16_t>(info_.height)};
  for (size_t i = 0; i < nodes_.size(); ++i) {
    const Node& n = nodes_[i];
    const std::string type = n.el["type"] | "";
    if (n.kind == Kind::Unknown) warnings.add(n.key + ": unknown type '" + type + "', drawn as a column");
    const char* iconName = n.kind == Kind::Icon ? (n.props["name"] | "") : (n.props["icon"] | "");
    if (*iconName && iconIndex(iconName) < 0) warnings.add(n.key + ": no icon named '" + iconName + "'");
    if (!n.visible) continue;
    JsonArray b = boxes[n.key].to<JsonArray>();
    b.add(n.box.x);
    b.add(n.box.y);
    b.add(n.box.w);
    b.add(n.box.h);
    if (n.box.intersect(screen) != n.box) {
      warnings.add(n.key + ": partly off screen at " + std::to_string(n.box.x) + "," +
                   std::to_string(n.box.y) + " size " + std::to_string(n.box.w) + "x" +
                   std::to_string(n.box.h));
    } else if (n.parent >= 0) {
      const Rect in = inner(n.parent, nodes_[n.parent].box);
      if (n.box.intersect(in) != n.box) {
        warnings.add(n.key + ": cut off by its parent " + nodes_[n.parent].key +
                     " (too little room; reduce sizes, gaps or padding)");
      }
    }
    if (n.box.h <= 0 || n.box.w <= 0) warnings.add(n.key + ": got no room and is not drawn");
    if (n.kind == Kind::Text && !(n.props["scroll"] | false)) {
      const FontId f = font(n.props["size"], theme_.fonts[2]);
      const std::string str = text(n.props["text"]);
      const int maxLines = n.props["lines"] | 0;
      const bool wrap = n.props["wrap"] | true;
      const auto lines = wrap ? wrapText(f, str, n.box.w, 0) : std::vector<std::string>{str};
      const bool cut = static_cast<int>(lines.size()) * lineHeight(f) > n.box.h ||
                       (maxLines > 0 && static_cast<int>(lines.size()) > maxLines) ||
                       (!wrap && textWidth(f, str) > n.box.w);
      if (cut) warnings.add(n.key + ": text does not fit and is cut off");
    }
    if (info_.touch && !theme_.pixel && interactive(static_cast<int16_t>(i)) &&
        (n.box.w < 28 || n.box.h < 28)) {
      warnings.add(n.key + ": " + std::to_string(n.box.w) + "x" + std::to_string(n.box.h) +
                   " is small to tap; make it at least 32 pixels");
    }
  }
  return toJson(doc.as<JsonVariantConst>());
}

// ---- Painting ----

void Screen::paintAll() {
  if (!begun_ || nodes_.empty()) return;
  const Rect screen{0, 0, static_cast<int16_t>(info_.width), static_cast<int16_t>(info_.height)};
  std::vector<Rect> dirty;
  std::map<std::string, Painted> now;
  for (size_t i = 0; i < nodes_.size(); ++i) {
    const Node& n = nodes_[i];
    if (!n.visible || n.box.empty()) continue;
    now[n.key] = Painted{n.box, n.hash};
  }
  if (fullRepaint_) {
    dirty.push_back(screen);
  } else {
    for (const auto& kv : now) {
      auto old = painted_.find(kv.first);
      if (old == painted_.end()) {
        dirty.push_back(kv.second.box);
      } else if (old->second.box != kv.second.box || old->second.hash != kv.second.hash) {
        dirty.push_back(old->second.box);
        dirty.push_back(kv.second.box);
      }
    }
    for (const auto& kv : painted_) {
      if (!now.count(kv.first)) dirty.push_back(kv.second.box);
    }
  }
  painted_ = std::move(now);
  fullRepaint_ = false;
  if (dirty.empty()) return;

  // Overlapping changes merge so nothing is drawn twice; many small ones become one.
  std::vector<Rect> merged;
  for (Rect r : dirty) {
    r = r.intersect(screen);
    if (r.empty()) continue;
    bool joined = true;
    while (joined) {
      joined = false;
      for (size_t k = 0; k < merged.size(); ++k) {
        if (!merged[k].intersect(r).empty()) {
          r = r.unite(merged[k]);
          merged.erase(merged.begin() + k);
          joined = true;
          break;
        }
      }
    }
    merged.push_back(r);
  }
  if (merged.size() > 12) {
    Rect all;
    for (const Rect& r : merged) all = all.unite(r);
    merged.assign(1, all);
  }
  for (const Rect& r : merged) paintRegion(r);
  display_.flush();
}

void Screen::paintRegion(const Rect& r) {
  for (int16_t y = r.y; y < r.bottom(); y = static_cast<int16_t>(y + bandRows_)) {
    const int16_t rows = static_cast<int16_t>(std::min<int>(bandRows_, r.bottom() - y));
    const Rect band{r.x, y, r.w, rows};
    Surface s(band_, band, !theme_.mono);
    s.fill(band, theme_.bg);
    paint(0, s, band);
    display_.write(band.x, band.y, band.w, band.h, band_);
  }
}

void Screen::paint(int16_t i, Surface& s, const Rect& clip) {
  const Node& n = nodes_[i];
  if (!n.visible) return;
  const Rect area = n.box.intersect(clip);
  if (area.empty()) return;
  s.clip = area;
  paintNode(i, s);
  for (int16_t c : n.children) paint(c, s, area);
  if (n.kind == Kind::Generative) {
    s.clip = area;
    paintGenerativeBusy(i, s);
  }
}

void Screen::paintNode(int16_t i, Surface& s) {
  const Node& n = nodes_[i];
  JsonObjectConst p = n.props;
  const Rect outer = n.box;
  const Rect b = inner(i, n.box);  // content sits inside the element's padding
  const bool pressed = i == pressed_;
  const bool focused = i == focus_;
  const FontId md = theme_.fonts[2];
  const FontId sm = theme_.fonts[1];
  const bool card = strcmp(p["variant"] | "", "card") == 0;
  const float radius = p["radius"].is<int>() ? p["radius"].as<float>() : theme_.radius;

  // Shared background and border.
  if (!p["background"].isNull() || card) {
    Color bg = color(p["background"], theme_.surface);
    if (pressed) bg = theme_.mono ? theme_.fg : blend(bg, theme_.fg, 40);
    s.roundRect(outer, radius, bg);
  }
  if (!p["border"].isNull() || card) {
    s.roundRect(outer, radius, color(p["border"], theme_.line), 1);
  }

  auto centeredText = [&](FontId f, const std::string& str, Rect r, Color c, const char* align) {
    const int16_t w = textWidth(f, str);
    int16_t x = r.x + (r.w - w) / 2;
    if (strcmp(align, "start") == 0) x = r.x;
    if (strcmp(align, "end") == 0) x = r.right() - w;
    const Font* fp = kFonts[static_cast<uint8_t>(f)];
    const int16_t y = r.y + (r.h - fp->lineHeight) / 2 + fp->ascent;
    s.text(f, x, y, str, c);
  };

  auto drawIcon = [&](const char* name, int16_t x, int16_t y, int16_t px, Color c) {
    const int idx = iconIndex(name);
    if (idx < 0) {
      s.roundRect(Rect{x, y, px, px}, 2, c, 1);
      return;
    }
    uint8_t src = 0;
    for (uint8_t k = 0; k < kIconSizeCount; ++k) {
      if (kIconSizes[k] >= px || k == kIconSizeCount - 1) {
        src = k;
        break;
      }
    }
    const uint8_t size = kIconSizes[src];
    s.mask(x, y, size, size, kIconBitmap + assetWord(&kIconOffsets[idx][src]), 4, c, px, px);
  };

  auto focusRing = [&](Rect r, float rad) {
    if (!focused) return;
    s.roundRect(r, rad, theme_.accent, theme_.pixel ? 1 : 2);
  };

  switch (n.kind) {
    case Kind::Text: {
      const FontId f = font(p["size"], md);
      const Color c = color(p["color"], theme_.fg);
      const std::string str = text(p["text"]);
      const char* align = p["align"] | "start";
      if (p["scroll"] | false) {
        const int16_t w = textWidth(f, str);
        const Font* fp = kFonts[static_cast<uint8_t>(f)];
        const int16_t y = b.y + (b.h - fp->lineHeight) / 2 + fp->ascent;
        if (w <= b.w) {
          centeredText(f, str, b, c, align);
        } else {
          const int16_t span = static_cast<int16_t>(w + b.w / 3);
          const int16_t off = static_cast<int16_t>((animFrame_ * (theme_.pixel ? 1 : 3)) % span);
          s.text(f, b.x - off, y, str, c);
          s.text(f, b.x - off + span, y, str, c);
        }
        break;
      }
      const auto lines = (p["wrap"] | true) ? wrapText(f, str, b.w, p["lines"] | 0)
                                            : std::vector<std::string>{str};
      const int16_t lh = lineHeight(f);
      int16_t y = b.y + std::max(0, (b.h - lh * static_cast<int>(lines.size())) / 2);
      for (const auto& l : lines) {
        centeredText(f, l, Rect{b.x, y, b.w, lh}, c, align);
        y = static_cast<int16_t>(y + lh);
      }
      break;
    }
    case Kind::Icon: {
      const int16_t px = std::min(b.w, b.h);
      drawIcon(p["name"] | "", b.x + (b.w - px) / 2, b.y + (b.h - px) / 2, px, color(p["color"], theme_.fg));
      break;
    }
    case Kind::Image: {
      const std::string key = std::string(p["src"] | "") + "@" + std::to_string(b.w) + "x" + std::to_string(b.h);
      Image* img = image(key);
      if (img && !img->data.empty()) {
        s.image(b.x, b.y, img->w, img->h, img->data.data(), img->mono);
      } else {
        s.roundRect(b, radius, theme_.surface);
        const int16_t px = std::min<int16_t>(theme_.pixel ? pixelIcon(theme_) : 24, std::min(b.w, b.h));
        drawIcon(img ? "alert" : "camera", b.x + (b.w - px) / 2, b.y + (b.h - px) / 2, px, theme_.subtle);
      }
      break;
    }
    case Kind::Stat: {
      const FontId vf = font(p["size"], theme_.fonts[4]);
      const std::string label = text(p["label"]);
      const std::string value = text(p["value"]);
      const std::string unit = text(p["unit"]);
      int16_t x = b.x;
      if (!p["icon"].isNull()) {
        const int16_t px = iconPx(theme_, p["icon_size"], theme_.pixel ? pixelIcon(theme_) : 24);
        drawIcon(p["icon"] | "", x, b.y + (b.h - px) / 2, px, color(p["icon_color"], theme_.muted));
        x = static_cast<int16_t>(x + px + theme_.gap);
      }
      const int16_t contentH = static_cast<int16_t>(lineHeight(vf) + (label.empty() ? 0 : lineHeight(sm)));
      int16_t y = b.y + std::max(0, (b.h - contentH) / 2);
      if (!label.empty()) {
        s.text(sm, x, y + kFonts[static_cast<uint8_t>(sm)]->ascent, label, theme_.muted);
        y = static_cast<int16_t>(y + lineHeight(sm));
      }
      const Font* vfp = kFonts[static_cast<uint8_t>(vf)];
      const int16_t end = s.text(vf, x, y + vfp->ascent, value, color(p["color"], theme_.fg));
      if (!unit.empty()) s.text(sm, end + 3, y + vfp->ascent, unit, theme_.muted);
      break;
    }
    case Kind::Progress: {
      const double lo = number(p["min"], 0);
      const double hi = number(p["max"], 100);
      const double v = number(p["value"], lo);
      const float t = hi > lo ? clamp01(static_cast<float>((v - lo) / (hi - lo))) : 0;
      Rect bar = b;
      if (!p["label"].isNull()) {
        const int16_t lh = lineHeight(sm);
        s.text(sm, b.x, b.y + kFonts[static_cast<uint8_t>(sm)]->ascent, text(p["label"]), theme_.muted);
        bar.y = static_cast<int16_t>(b.y + lh + 4);
        bar.h = static_cast<int16_t>(b.h - lh - 4);
      }
      if (theme_.mono) {
        s.roundRect(bar, 1, theme_.fg, 1);
      } else {
        s.roundRect(bar, bar.h / 2.0f, theme_.raised);
      }
      Rect fill = bar;
      fill.w = static_cast<int16_t>(std::lround(bar.w * t));
      if (fill.w > 0) s.roundRect(fill, theme_.mono ? 1 : bar.h / 2.0f, color(p["color"], theme_.accent));
      break;
    }
    case Kind::Gauge: {
      const double lo = number(p["min"], 0);
      const double hi = number(p["max"], 100);
      const double v = number(p["value"], lo);
      const float t = hi > lo ? clamp01(static_cast<float>((v - lo) / (hi - lo))) : 0;
      const float side = std::min(b.w, b.h);
      const float thick = p["thickness"] | (theme_.pixel ? 3.0f : side / 11);
      const float rad = side / 2 - thick / 2 - 1;
      const float cx = b.x + b.w / 2.0f;
      const float cy = b.y + b.h / 2.0f;
      const float a0 = kPi * 0.75f;
      const float a1 = kPi * 2.25f;
      s.arc(cx, cy, rad, thick, a0, a1, theme_.mono ? 0x0000 : theme_.raised);
      if (theme_.mono) s.arc(cx, cy, rad, 1, a0, a1, theme_.fg);
      if (t > 0) s.arc(cx, cy, rad, thick, a0, a0 + (a1 - a0) * t, color(p["color"], theme_.accent));
      const FontId vf = side >= 120 ? theme_.fonts[4] : (side >= 70 ? theme_.fonts[3] : md);
      std::string value = text(p["value"]);
      const std::string unit = text(p["unit"]);
      if (!unit.empty()) value += unit;
      const Font* vfp = kFonts[static_cast<uint8_t>(vf)];
      const int16_t vw = textWidth(vf, value);
      s.text(vf, static_cast<int16_t>(cx - vw / 2), static_cast<int16_t>(cy - vfp->lineHeight / 2 + vfp->ascent), value, theme_.fg);
      const std::string label = text(p["label"]);
      if (!label.empty()) {
        const int16_t lw = textWidth(sm, label);
        s.text(sm, static_cast<int16_t>(cx - lw / 2), static_cast<int16_t>(cy + rad * 0.72f + kFonts[static_cast<uint8_t>(sm)]->ascent / 2), label, theme_.muted);
      }
      break;
    }
    case Kind::Sparkline: {
      std::vector<float> pts;
      if (p["data"].is<JsonArrayConst>()) {
        for (JsonVariantConst v : p["data"].as<JsonArrayConst>()) pts.push_back(v.as<float>());
      } else {
        auto it = series_.find(n.key);
        if (it != series_.end()) pts = it->second.points;
      }
      if (pts.empty()) break;
      float lo = pts[0];
      float hi = pts[0];
      for (float v : pts) {
        lo = std::min(lo, v);
        hi = std::max(hi, v);
      }
      if (!p["min"].isNull()) lo = static_cast<float>(number(p["min"], lo));
      if (!p["max"].isNull()) hi = static_cast<float>(number(p["max"], hi));
      if (hi - lo < 1e-6f) {
        hi += 1;
        lo -= 1;
      }
      const float width = theme_.pixel ? 1.0f : 2.0f;
      const float pad = width;
      const Color c = color(p["color"], theme_.accent);
      const size_t cap = std::max<size_t>(2, pts.size());
      auto px = [&](size_t k) { return b.x + pad + (b.w - 2 * pad) * k / static_cast<float>(cap - 1); };
      auto py = [&](float v) { return b.y + pad + (b.h - 2 * pad) * (1 - (v - lo) / (hi - lo)); };
      if (pts.size() == 1) {
        s.circle(px(0), py(pts[0]), width, c);
        break;
      }
      for (size_t k = 1; k < pts.size(); ++k) s.line(px(k - 1), py(pts[k - 1]), px(k), py(pts[k]), width, c);
      break;
    }
    case Kind::Divider:
      s.fill(b, color(p["color"], theme_.line));
      break;
    case Kind::Badge: {
      const Color bg = color(p["color"], theme_.raised);
      const Color fg = luma(bg) > 140 ? rgb565(0x0b0b0c) : theme_.fg;
      if (theme_.mono) {
        s.roundRect(b, b.h / 2.0f, theme_.fg, 1);
      } else {
        s.roundRect(b, b.h / 2.0f, bg);
      }
      centeredText(sm, text(p["text"]), b, theme_.mono ? theme_.fg : fg, "center");
      break;
    }
    case Kind::Button: {
      const std::string variant = p["variant"] | "secondary";
      Color bg = theme_.raised;
      Color fg = theme_.fg;
      bool outline = theme_.mono;
      if (variant == "primary") {
        bg = color(p["color"], theme_.accent);
        fg = luma(bg) > 140 ? rgb565(0x0b0b0c) : rgb565(0xffffff);
        outline = false;
      } else if (variant == "danger") {
        bg = theme_.danger;
        fg = rgb565(0x0b0b0c);
        outline = false;
      } else if (variant == "ghost") {
        bg = theme_.bg;
        outline = false;
      } else if (!p["color"].isNull()) {
        bg = color(p["color"], bg);
        fg = luma(bg) > 140 ? rgb565(0x0b0b0c) : rgb565(0xffffff);
      }
      if (theme_.mono) {
        bg = 0x0000;
        fg = 0xffff;
        if (variant == "primary" || variant == "danger") {
          bg = 0xffff;
          fg = 0x0000;
        }
      }
      if (pressed || (focused && theme_.mono)) {
        if (theme_.mono) {
          std::swap(bg, fg);
        } else {
          bg = blend(bg, luma(bg) > 140 ? rgb565(0x000000) : rgb565(0xffffff), 50);
        }
      }
      if (p["disabled"] | false) fg = theme_.subtle;
      s.roundRect(b, radius, bg);
      if (outline && !(pressed || focused)) s.roundRect(b, radius, theme_.fg, 1);
      if (variant == "secondary" && !theme_.mono) s.roundRect(b, radius, theme_.line, 1);
      if (!theme_.mono) focusRing(b, radius);
      const FontId f = font(p["size"], md);
      const std::string label = text(p["label"]);
      const int16_t icon = p["icon"].isNull() ? 0 : iconPx(theme_, p["icon_size"], theme_.pixel ? pixelIcon(theme_) : 20);
      const int16_t gapIcon = icon && !label.empty() ? 6 : 0;
      const int16_t w = textWidth(f, label) + icon + gapIcon;
      int16_t x = b.x + (b.w - w) / 2;
      if (icon) {
        drawIcon(p["icon"] | "", x, b.y + (b.h - icon) / 2, icon, fg);
        x = static_cast<int16_t>(x + icon + gapIcon);
      }
      if (!label.empty()) centeredText(f, label, Rect{x, b.y, static_cast<int16_t>(b.right() - x), b.h}, fg, "start");
      break;
    }
    case Kind::Toggle: {
      const bool on = truthy(p["value"]);
      const std::string label = text(p["label"]);
      const int16_t trackH = theme_.pixel ? std::max<int16_t>(6, lineHeight(md) - 4) : 24;
      const int16_t trackW = static_cast<int16_t>(trackH * 2 - (theme_.pixel ? 0 : 4));
      const Rect track{static_cast<int16_t>(label.empty() ? b.x + (b.w - trackW) / 2 : b.right() - trackW),
                       static_cast<int16_t>(b.y + (b.h - trackH) / 2), trackW, trackH};
      if (!label.empty()) centeredText(md, label, Rect{b.x, b.y, static_cast<int16_t>(track.x - b.x), b.h}, theme_.fg, "start");
      const Color onColor = color(p["color"], theme_.accent);
      if (theme_.mono) {
        s.roundRect(track, trackH / 2.0f, theme_.fg, on ? 0 : 1);
      } else {
        s.roundRect(track, trackH / 2.0f, on ? onColor : theme_.raised);
        if (!on) s.roundRect(track, trackH / 2.0f, theme_.line, 1);
      }
      const float knobR = trackH / 2.0f - (theme_.pixel ? 1.5f : 3.0f);
      const float kx = on ? track.right() - trackH / 2.0f : track.x + trackH / 2.0f;
      Color knob = on ? (luma(onColor) > 140 ? theme_.bg : rgb565(0xffffff)) : theme_.muted;
      if (theme_.mono) knob = on ? 0x0000 : 0xffff;
      s.circle(kx, track.y + trackH / 2.0f, std::max(1.0f, knobR + (pressed ? 1 : 0)), knob);
      if (focused) s.roundRect(Rect{static_cast<int16_t>(track.x - 2), static_cast<int16_t>(track.y - 2), static_cast<int16_t>(trackW + 4), static_cast<int16_t>(trackH + 4)}, trackH / 2.0f + 2, theme_.accent, theme_.pixel ? 1 : 2);
      break;
    }
    case Kind::Slider: {
      const double lo = number(p["min"], 0);
      const double hi = number(p["max"], 100);
      const double v = pressed && dragging_ ? dragValue_ : number(p["value"], lo);
      const float t = hi > lo ? clamp01(static_cast<float>((v - lo) / (hi - lo))) : 0;
      if (!p["label"].isNull()) {
        const int16_t asc = kFonts[static_cast<uint8_t>(sm)]->ascent;
        s.text(sm, b.x, b.y + asc, text(p["label"]), theme_.muted);
        std::string valueText = p["format"].is<const char*>()
                                    ? formatValue(p["format"].as<const char*>(), DeviceValue(v))
                                    : plainText(DeviceValue(v));
        const std::string unit = text(p["unit"]);
        valueText += unit;
        s.text(sm, b.right() - textWidth(sm, valueText), b.y + asc, valueText, focused && editing_ ? theme_.accent : theme_.fg);
      }
      const Rect track = sliderTrack(i);
      const float th = theme_.pixel ? 1 : 4;
      const Color fill = color(p["color"], theme_.accent);
      s.roundRect(Rect{track.x, static_cast<int16_t>(track.y - th / 2), track.w, static_cast<int16_t>(th)}, th / 2, theme_.mono ? theme_.fg : theme_.raised);
      const int16_t fw = static_cast<int16_t>(track.w * t);
      if (fw > 0 && !theme_.mono) s.roundRect(Rect{track.x, static_cast<int16_t>(track.y - th / 2), fw, static_cast<int16_t>(th)}, th / 2, fill);
      const float knob = theme_.pixel ? 3 : (pressed ? 11 : 9);
      s.circle(track.x + fw, track.y, knob, theme_.mono ? theme_.fg : rgb565(0xffffff));
      if (focused) {
        s.circle(track.x + fw, track.y, knob + (editing_ ? 3 : 2), theme_.accent);
        s.circle(track.x + fw, track.y, knob, theme_.mono ? theme_.bg : rgb565(0xffffff));
      }
      break;
    }
    case Kind::Stepper: {
      const int16_t btn = b.h;
      const std::string value = text(p["value"]);
      Rect area = b;
      if (!p["label"].isNull()) {
        centeredText(md, text(p["label"]), b, theme_.fg, "start");
        const int16_t controls = static_cast<int16_t>(2 * btn + std::max<int>(textWidth(md, value), textWidth(md, "000")) + 2 * theme_.gap);
        area.x = static_cast<int16_t>(b.right() - controls);
        area.w = controls;
      }
      const Rect minus{area.x, area.y, btn, btn};
      const Rect plus{static_cast<int16_t>(area.right() - btn), area.y, btn, btn};
      for (const Rect& r : {minus, plus}) {
        if (theme_.mono) {
          s.roundRect(r, radius, theme_.fg, 1);
        } else {
          s.roundRect(r, radius, theme_.raised);
          s.roundRect(r, radius, theme_.line, 1);
        }
      }
      const int16_t ip = std::min<int16_t>(theme_.pixel ? pixelIcon(theme_) : 20, btn - 4);
      drawIcon("minus", minus.x + (btn - ip) / 2, minus.y + (btn - ip) / 2, ip, theme_.fg);
      drawIcon("plus", plus.x + (btn - ip) / 2, plus.y + (btn - ip) / 2, ip, theme_.fg);
      const std::string shown = value + text(p["unit"]);
      centeredText(md, shown, Rect{minus.right(), area.y, static_cast<int16_t>(plus.x - minus.right()), btn},
                   focused && editing_ ? theme_.accent : theme_.fg, "center");
      focusRing(area, radius);
      break;
    }
    case Kind::Segmented: {
      JsonArrayConst options = p["options"];
      const size_t count = std::max<size_t>(1, options.size());
      const std::string current = text(p["value"]);
      if (theme_.mono) {
        s.roundRect(b, radius, theme_.fg, 1);
      } else {
        s.roundRect(b, radius, theme_.surface);
        s.roundRect(b, radius, theme_.line, 1);
      }
      for (size_t k = 0; k < options.size(); ++k) {
        const int16_t x0 = static_cast<int16_t>(b.x + b.w * k / count);
        const int16_t x1 = static_cast<int16_t>(b.x + b.w * (k + 1) / count);
        const Rect seg{x0, b.y, static_cast<int16_t>(x1 - x0), b.h};
        JsonVariantConst o = options[k];
        const std::string label = o.is<JsonObjectConst>() ? text(o["label"].isNull() ? o["value"] : o["label"]) : text(o);
        const bool sel = optionValue(o) == current;
        if (sel) {
          const Rect pill{static_cast<int16_t>(seg.x + 2), static_cast<int16_t>(seg.y + 2), static_cast<int16_t>(seg.w - 4), static_cast<int16_t>(seg.h - 4)};
          s.roundRect(pill, std::max(0.0f, radius - 2), theme_.mono ? theme_.fg : color(p["color"], theme_.accent));
        }
        Color fg = sel ? (theme_.mono ? 0x0000 : theme_.accentFg) : theme_.muted;
        if (sel && !theme_.mono && !p["color"].isNull()) fg = luma(color(p["color"], theme_.accent)) > 140 ? rgb565(0x0b0b0c) : rgb565(0xffffff);
        centeredText(theme_.pixel ? md : sm, label, seg, fg, "center");
      }
      focusRing(b, radius);
      break;
    }
    case Kind::Generative: {
      bool hasContent = false;
      for (int16_t c : n.children) hasContent = hasContent || nodes_[c].visible;
      const bool busy = text(p["status"]) == "thinking" || awaiting_ == n.key;
      const float spin = animFrame_ * 0.45f;
      const float r = theme_.pixel ? 3.5f : 9;
      if (!hasContent) {
        const std::string ph = text(p["placeholder"]);
        const auto lines = wrapText(sm, ph, b.w, 3);
        int16_t total = static_cast<int16_t>(lines.size() * lineHeight(sm) + (busy ? (theme_.pixel ? 10 : 28) : 0));
        int16_t y = b.y + (b.h - total) / 2;
        if (busy) {
          s.arc(b.x + b.w / 2.0f, y + r + 1, r, theme_.pixel ? 1.5f : 2.5f, spin, spin + kPi * 1.3f, theme_.muted);
          y = static_cast<int16_t>(y + (theme_.pixel ? 10 : 28));
        }
        for (const auto& l : lines) {
          centeredText(sm, l, Rect{b.x, y, b.w, lineHeight(sm)}, theme_.muted, "center");
          y = static_cast<int16_t>(y + lineHeight(sm));
        }
      }
      break;
    }
    default:
      break;
  }
}

void Screen::paintGenerativeBusy(int16_t i, Surface& s) {
  const Node& n = nodes_[i];
  bool hasContent = false;
  for (int16_t c : n.children) hasContent = hasContent || nodes_[c].visible;
  if (!hasContent) return;
  if (!(text(n.props["status"]) == "thinking" || awaiting_ == n.key)) return;
  // Over existing content the spinner sits in the corner, so the user still sees what they tapped.
  const float r = theme_.pixel ? 3.5f : 8;
  const float spin = animFrame_ * 0.45f;
  const float cx = n.box.right() - r - (theme_.pixel ? 2 : 8);
  const float cy = n.box.y + r + (theme_.pixel ? 2 : 8);
  s.clip = n.box.intersect(s.clip);
  if (!theme_.mono) s.circle(cx, cy, r + 4, theme_.bg);
  s.arc(cx, cy, r, theme_.pixel ? 1.5f : 2.5f, spin, spin + kPi * 1.3f, theme_.fg);
}

}  // namespace ui
}  // namespace atom
