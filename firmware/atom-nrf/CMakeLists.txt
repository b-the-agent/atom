cmake_minimum_required(VERSION 3.20.0)

set(DTC_OVERLAY_FILE ${CMAKE_CURRENT_LIST_DIR}/app.overlay)
if(EXISTS ${CMAKE_CURRENT_LIST_DIR}/boards/${BOARD}.overlay)
  list(APPEND EXTRA_DTC_OVERLAY_FILE ${CMAKE_CURRENT_LIST_DIR}/boards/${BOARD}.overlay)
endif()
if(EXISTS ${CMAKE_CURRENT_LIST_DIR}/boards/${BOARD}.conf)
  list(APPEND EXTRA_CONF_FILE ${CMAKE_CURRENT_LIST_DIR}/boards/${BOARD}.conf)
endif()

find_package(Zephyr REQUIRED HINTS $ENV{ZEPHYR_BASE})
project(atom_nrf)

include(FetchContent)
FetchContent_Declare(ArduinoJson
  GIT_REPOSITORY https://github.com/bblanchon/ArduinoJson.git
  GIT_TAG v7.4.3
  GIT_SHALLOW TRUE
)
FetchContent_GetProperties(ArduinoJson)
if(NOT arduinojson_POPULATED)
  FetchContent_Populate(ArduinoJson)
endif()

# The wire protocol is shared with the Arduino SDK.
set(ATOM_SDK ${CMAKE_CURRENT_LIST_DIR}/../sdk/src)

target_sources(app PRIVATE
  src/main.cpp
  src/shell.c
  src/atom/atom.cpp
  src/atom/mesh.cpp
  ${ATOM_SDK}/DeviceOSProtocol.cpp
  src/particle/module_info.c
  src/particle/bootloader.c
)
target_sources_ifdef(CONFIG_ATOM_ESP32_NCP app PRIVATE src/ncp/esp32_ncp.c src/ncp/gsm0710.c)
target_sources_ifdef(CONFIG_ATOM_WS_UPLINK app PRIVATE src/atom/ws_uplink.cpp)
target_sources_ifdef(CONFIG_ATOM_CONNECT_GATEWAY app PRIVATE src/atom/connect_gateway.cpp)
target_sources_ifdef(CONFIG_ATOM_CONNECT_NODE app PRIVATE src/atom/connect_node.cpp)
target_include_directories(app PRIVATE src src/particle src/atom ${ATOM_SDK} ${arduinojson_SOURCE_DIR}/src)

zephyr_linker_sources(ROM_START SORT_KEY 0x1particle src/particle/module_info.ld)

set(ATOM_IMAGE ${CMAKE_BINARY_DIR}/zephyr/atom-${BOARD}.bin)
add_custom_command(
  OUTPUT ${ATOM_IMAGE}
  COMMAND ${PYTHON_EXECUTABLE} ${CMAKE_CURRENT_LIST_DIR}/scripts/particle_module.py
          ${CMAKE_BINARY_DIR}/zephyr/zephyr.bin ${ATOM_IMAGE}
  DEPENDS ${CMAKE_BINARY_DIR}/zephyr/zephyr.bin ${CMAKE_CURRENT_LIST_DIR}/scripts/particle_module.py
)
add_custom_target(atom_image ALL DEPENDS ${ATOM_IMAGE})
