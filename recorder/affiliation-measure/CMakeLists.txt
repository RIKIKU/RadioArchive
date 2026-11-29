# The temporary affiliation_measure plugin (research only), built out of tree
# against an installed trunk-recorder exactly as recorder/plugin is:
#
#   cmake -S recorder/affiliation-measure -B build && cmake --build build
#
# gives build/libaffiliation_measure.so. The Dockerfile beside this builds it
# against the pinned trunk-recorder image.
cmake_minimum_required(VERSION 3.16)
project(affiliation_measure LANGUAGES CXX VERSION 0.1.0)

set(CMAKE_CXX_STANDARD 17)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
if(NOT CMAKE_BUILD_TYPE)
  set(CMAKE_BUILD_TYPE Release)
endif()

set(TR_INCLUDE_DIR /usr/local/include/trunk-recorder CACHE PATH "trunk-recorder's installed headers")
if(NOT EXISTS ${TR_INCLUDE_DIR}/plugin_manager/plugin_api.h)
  message(FATAL_ERROR "trunk-recorder headers not found in ${TR_INCLUDE_DIR}")
endif()

find_package(Boost REQUIRED COMPONENTS log)
find_package(Gnuradio REQUIRED COMPONENTS runtime blocks fft filter analog)
math(EXPR GNURADIO_VERSION "(${Gnuradio_VERSION_MAJOR} / 10) << 20 | (${Gnuradio_VERSION_MAJOR} % 10) << 16 | (${Gnuradio_VERSION_MINOR} / 10) << 12 | (${Gnuradio_VERSION_MINOR} % 10) << 8 | (${Gnuradio_VERSION_PATCH} / 10) << 4 | (${Gnuradio_VERSION_PATCH} % 10)")

add_library(affiliation_measure MODULE affiliation_measure.cc)
target_include_directories(affiliation_measure PRIVATE ${TR_INCLUDE_DIR})
target_compile_definitions(affiliation_measure PRIVATE
  BOOST_LOG_DYN_LINK
  GNURADIO_VERSION=${GNURADIO_VERSION}
  AFFILIATION_MEASURE_VERSION="${PROJECT_VERSION}")
target_compile_options(affiliation_measure PRIVATE -Wall -Wextra -Wno-unused-parameter)
target_link_options(affiliation_measure PRIVATE -Wl,--no-undefined)
target_link_libraries(affiliation_measure PRIVATE
  Boost::log
  gnuradio::gnuradio-runtime
  gnuradio::gnuradio-blocks
  gnuradio::gnuradio-filter
  gnuradio::gnuradio-analog)
