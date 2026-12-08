#ifndef DEVICE_OS_H
#define DEVICE_OS_H

#include "DeviceOSClient.h"
#include "DeviceOSConfig.h"
#include "DeviceOSLed.h"
#include "DeviceOSOTA.h"
#include "DeviceOSProtocol.h"
#include "DeviceOSScope.h"
#include "DeviceOSStatusDisplays.h"
#include "DeviceOSSystem.h"
#include "DeviceOSTelemetry.h"
#include "DeviceOSWiFi.h"

using DeviceOS = deviceos::DeviceOSClient;
using DeviceOSOptions = deviceos::DeviceOSOptions;
using DeviceOSEvent = deviceos::DeviceEvent;
using DeviceOSValue = deviceos::DeviceValue;
using DeviceOSOtaProgress = deviceos::OtaProgress;
using DeviceOSSpan = deviceos::TelemetrySpan;
using DeviceOSRecord = deviceos::TelemetryRecord;
using DeviceOSTelemetry = deviceos::Telemetry;
using DeviceOSLogLevel = deviceos::LogLevel;
using DeviceOSTraceParent = deviceos::TraceParent;
using DeviceOSLedger = deviceos::Ledger;
using DeviceOSPowerVitals = deviceos::PowerVitals;

// Particle Device OS names: PRIVATE, WITH_ACK, ContentType::JSON, NOW, cloud_status,
// SystemSleepConfiguration, RESET_REASON_*, ... and `Particle` / `System` as the sketch's
// DeviceOS client, so `Particle.publish(...)` and `System.reset()` work next to `device.*`.
#ifndef DEVICEOS_NO_PARTICLE_ALIASES
using namespace deviceos::particle;
using deviceos::Ledger;
#ifndef Particle
#define Particle (::deviceos::DeviceOSClient::instance())
#endif
#ifndef System
#define System (::deviceos::DeviceOSClient::instance())
#endif
#endif

// The status LED, with Particle's names.
using deviceos::LEDStatus;
using deviceos::LEDSystemTheme;
using deviceos::RGB;
using deviceos::StatusDisplay;
using deviceos::StatusMonoLed;
using deviceos::StatusNeoPixel;

#endif  // DEVICE_OS_H
