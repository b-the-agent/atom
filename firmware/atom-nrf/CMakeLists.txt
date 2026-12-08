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

target_sources(app PRIVATE
  src/main.c
  src/particle/module_info.c
  src/particle/bootloader.c
)
target_include_directories(app PRIVATE src src/particle)

zephyr_linker_sources(ROM_START SORT_KEY 0x1particle src/particle/module_info.ld)

set(ATOM_IMAGE ${CMAKE_BINARY_DIR}/zephyr/atom-${BOARD}.bin)
add_custom_command(
  OUTPUT ${ATOM_IMAGE}
  COMMAND ${PYTHON_EXECUTABLE} ${CMAKE_CURRENT_LIST_DIR}/scripts/particle_module.py
          ${CMAKE_BINARY_DIR}/zephyr/zephyr.bin ${ATOM_IMAGE}
  DEPENDS ${CMAKE_BINARY_DIR}/zephyr/zephyr.bin ${CMAKE_CURRENT_LIST_DIR}/scripts/particle_module.py
)
add_custom_target(atom_image ALL DEPENDS ${ATOM_IMAGE})
