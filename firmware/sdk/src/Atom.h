#ifndef ATOM_H
#define ATOM_H

#include "AtomAutomation.h"
#include "AtomClient.h"
#include "AtomComponents.h"
#include "AtomConfig.h"
#include "AtomHardware.h"
#include "AtomInputs.h"
#include "AtomLed.h"
#include "AtomOTA.h"
#include "AtomProtocol.h"
#include "AtomScope.h"
#include "AtomState.h"
#include "AtomStatusDisplays.h"
#include "AtomSystem.h"
#include "AtomTelemetry.h"
#include "AtomUI.h"
#include "AtomWiFi.h"

using Atom = atom::AtomClient;
using AtomOptions = atom::AtomOptions;
using AtomEvent = atom::DeviceEvent;
using AtomValue = atom::DeviceValue;
using AtomOtaProgress = atom::OtaProgress;
using AtomSpan = atom::TelemetrySpan;
using AtomRecord = atom::TelemetryRecord;
using AtomTelemetry = atom::Telemetry;
using AtomLogLevel = atom::LogLevel;
using AtomTraceParent = atom::TraceParent;
using AtomLedger = atom::Ledger;
using AtomConnectorResult = atom::ConnectorResult;
using AtomPowerVitals = atom::PowerVitals;
using atom::UpdateOffer;
using atom::UpdatePolicy;

// Particle Device OS names: PRIVATE, WITH_ACK, ContentType::JSON, NOW, cloud_status,
// SystemSleepConfiguration, RESET_REASON_*, ... and `Particle` / `System` as the sketch's
// Atom client, so `Particle.publish(...)` and `System.reset()` work next to `device.*`.
#ifndef ATOM_NO_PARTICLE_ALIASES
using namespace atom::particle;
using atom::Ledger;
#ifndef Particle
#define Particle (::atom::AtomClient::instance())
#endif
#ifndef System
#define System (::atom::AtomClient::instance())
#endif
#endif
using AtomResult = atom::FunctionResult;

// The status LED, with Particle's names.
using atom::LEDStatus;
using atom::LEDSystemTheme;
using atom::RGB;
using atom::StatusDisplay;
using atom::StatusMonoLed;
using atom::StatusRgbLed;
using atom::StatusNeoPixel;

// Short names for states, components, hardware and LED constants. Define ATOM_NO_GLOBAL_NAMES
// when the sketch or another library already uses one (State, Button and Color are common) and
// write atom::Button, atom::Color::Red and so on instead.
#ifndef ATOM_NO_GLOBAL_NAMES
namespace Color = atom::Color;
namespace Pattern = atom::Pattern;
namespace Speed = atom::Speed;
namespace Priority = atom::Priority;
using Event = atom::DeviceEvent;
using Fields = atom::Fields;
using atom::Battery;
using atom::BinarySensor;
using atom::Button;
using atom::Buzzer;
using atom::Choice;
using atom::Component;
using atom::Counter;
using atom::Cover;
using atom::DigitalOutput;
using atom::DimmableLed;
using atom::Encoder;
using atom::Fan;
using atom::LedStrip;
using atom::Light;
using atom::NeoPixelStrip;
using atom::Output;
using atom::PixelOutput;
using atom::Polarity;
using atom::PwmOutput;
using atom::Relay;
using atom::Sensor;
using atom::ServoMotor;
using atom::ServoOutput;
using atom::State;
using atom::Switch;
using atom::Thermostat;
using atom::TimerId;
using atom::ToneOutput;
using atom::Trigger;
using atom::Valve;
using atom::ui::Screen;
using ScreenKey = atom::ui::Key;
#endif

#endif  // ATOM_H
