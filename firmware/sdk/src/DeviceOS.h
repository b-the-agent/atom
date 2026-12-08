#ifndef DEVICE_OS_H
#define DEVICE_OS_H

#include "DeviceOSClient.h"
#include "DeviceOSConfig.h"
#include "DeviceOSOTA.h"
#include "DeviceOSProtocol.h"
#include "DeviceOSWiFi.h"

using DeviceOS = deviceos::DeviceOSClient;
using DeviceOSOptions = deviceos::DeviceOSOptions;
using DeviceOSEvent = deviceos::DeviceEvent;
using DeviceOSValue = deviceos::DeviceValue;
using DeviceOSOtaProgress = deviceos::OtaProgress;

#endif  // DEVICE_OS_H
