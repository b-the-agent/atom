#ifndef DEVICE_OS_H
#define DEVICE_OS_H

#include "DeviceOSClient.h"
#include "DeviceOSConfig.h"
#include "DeviceOSOTA.h"
#include "DeviceOSProtocol.h"
#include "DeviceOSScope.h"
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

#endif  // DEVICE_OS_H
