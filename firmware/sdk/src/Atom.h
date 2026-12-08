#ifndef ATOM_H
#define ATOM_H

#include "AtomClient.h"
#include "AtomConfig.h"
#include "AtomLed.h"
#include "AtomOTA.h"
#include "AtomProtocol.h"
#include "AtomScope.h"
#include "AtomStatusDisplays.h"
#include "AtomSystem.h"
#include "AtomTelemetry.h"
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

// The status LED, with Particle's names.
using atom::LEDStatus;
using atom::LEDSystemTheme;
using atom::RGB;
using atom::StatusDisplay;
using atom::StatusMonoLed;
using atom::StatusNeoPixel;

#endif  // ATOM_H
