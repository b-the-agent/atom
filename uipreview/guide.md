# Designing Atom device screens

A device screen shows a **spec**: a flat map of elements. Atom stores each screen's current spec, pushes changes to the device in real time, and draws previews with the firmware's own renderer, so a preview is exactly what the panel shows.

```json
{
  "root": "app",
  "state": {"tab": "home"},
  "theme": {"accent": "#22d3ee"},
  "elements": {
    "app": {"type": "column", "props": {"padding": 10, "gap": 8}, "children": ["title", "lamp"]},
    "title": {"type": "text", "props": {"text": "Desk", "size": "lg"}},
    "lamp": {"type": "toggle", "props": {"label": "Lamp", "value": {"$bind": "/lamp"}}}
  }
}
```

Each element has `type`, optional `props`, `children` (keys of other elements, for containers), `visible` (a condition) and `on` (events to actions). Keys are 1 to 48 letters, digits, `_ . : -`; keep them stable, since patches and events name them.

## Values

- `{"$state": "/temp"}` reads the screen's `state`, or else the device variable or State named `temp` (dots are fine: `/lamp.brightness`). Add `"format": "%.1f"` to format a number, `"default"` for a missing value.
- `{"$bind": "/lamp"}` on a control's `value` reads it and writes the user's change back, to the state or straight to the device's variable or State, on the device itself.
- `visible`: `true`/`false`, or `{"$state": "/tab", "eq": "home"}` with one of `eq neq gt gte lt lte`, and `"not": true` to invert.

## Actions

`on` maps an event (`press`, `long_press`, `change`, `back`) to one action or a list. Actions run on the device, so the screen works offline. Any element with `on.press` becomes tappable, such as a card column.

## Design for the panel

Sizes are pixels on the reported display. Check `display` before designing:

- **Color touch TFT (CYD, 320x240)**: Geist text from 11 to 48 px, AA graphics. One or two columns. Controls at least 32 px tall; the default control height is 40. Use `variant: "card"` tiles, `stat`, `gauge`, `segmented` + `pages` for tabs. About 6 rows of controls fit.
- **Monochrome OLED (128x64, depth 1)**: crisp pixel fonts (`md` is 6x12), black and white only, no images. About 4 lines of `md`. Usually driven by keys (next / previous / select), which move a focus ring through the controls, so put the most-used control first.
- **LED matrix (kind matrix, 32x8 to 64x64)**: pixel fonts from 5x8; one line of `text` (with `scroll: true` for longer text), icons at 8 px, bold colors.

Colors: theme tokens `bg surface raised line fg muted subtle accent accent_fg signal warn danger`, `#rrggbb`, or `white black red orange amber yellow green teal cyan blue indigo purple pink gray`. `signal` (green) means live or online. Monochrome panels map every color to black or white.

## Workflow

1. `get_ui_catalog` with the device: its displays, the element reference, icons.
2. `get_device_screen` for the current spec and revision.
3. `preview_ui` to see a draft (a PNG plus warnings: cut-off text, elements off screen, small tap targets, unknown icons). Fix every warning.
4. `patch_device_screen` with RFC 6902 ops for small changes (it also returns warnings), or `set_device_screen` to replace it. `pin: true` keeps your spec across reboots; otherwise the firmware's own spec returns when the device restarts. `reset_device_screen` restores the firmware's spec.
5. `preview_device_screen` shows what the device shows now, with its live variable values.

Patch paths: `/elements/<key>` (add an element), `/elements/<key>/props/<prop>`, `/elements/<parent>/children/-` (append), `/state/<name>`. Add an element before naming it as a child.

## Generative regions

A `generative` element is a region an agent fills while the user taps through it:

1. Find it in the spec (its `prompt` prop says what it is for).
2. Patch children into it: add elements, then set `/elements/<region>/children`. Prefix their keys with the region's key, such as `agent.q1`, to keep them apart from the firmware's.
3. `wait_for_screen_events` returns every press or change inside it, with the element key and value. The device shows a spinner in the region until your next patch, so answer each event with a patch, even just `"status": "thinking"` while you work.
4. Replace the region's children for the next step. Keep each step to what fits on the panel.

## Remote resources

- `slot` elements load a team UI view by name (`set_ui_view`), so firmware can declare where a remotely defined part goes.
- `image` elements load a team asset (`upload_ui_asset`), resized and converted for the panel by Atom.
