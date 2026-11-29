# The temporary affiliation_measure plugin (research only; not part of any
# release). Built like recorder/plugin: the same toolchain and the headers
# from the same trunk-recorder image, by digest. That digest is the one
# running on the real recorder (robotastic/trunk-recorder:latest there,
# reporting 5.2.0 commit f0ace2c, which is the v5.2.1 tag's commit).
#
#   docker buildx build recorder/affiliation-measure --target so --output type=local,dest=out
#   docker buildx build recorder/affiliation-measure --target p25gen --output type=local,dest=out
#   docker buildx build recorder/affiliation-measure -t affiliation-measure:dev --load
#
# The last is trunk-recorder with the plugin in it, for the load test only.
ARG TR_IMAGE=robotastic/trunk-recorder@sha256:c3e425858bfca16c609d8612808a83f06b0f376d950d11733d7c25b2a28f8866
ARG UBUNTU_IMAGE=ubuntu:24.04@sha256:562111b88caa79c71391c0c4d3c2114a7d5c35915c20561fd893cb1e07929e6b

FROM ${TR_IMAGE} AS trunk-recorder

FROM ${UBUNTU_IMAGE} AS toolchain
RUN apt-get update \
 && DEBIAN_FRONTEND=noninteractive apt-get install --no-install-recommends -y \
      build-essential ca-certificates cmake git gnuradio-dev libboost-dev \
      libboost-filesystem-dev libboost-log-dev libboost-program-options-dev \
 && rm -rf /var/lib/apt/lists/*

FROM toolchain AS build
COPY --from=trunk-recorder /usr/local/include/trunk-recorder /usr/local/include/trunk-recorder
COPY CMakeLists.txt affiliation_measure.cc /src/
RUN cmake -S /src -B /build \
 && cmake --build /build -j"$(nproc)" \
 && strip --strip-unneeded /build/libaffiliation_measure.so

# The fixture generator with affiliations, for the load test.
FROM toolchain AS p25gen-build
ARG TR_TAG=v5.2.1
ARG TR_COMMIT=f0ace2cb6e4c6c69009aa9b8c9c3bc5c2824cffa
RUN git clone --quiet --depth 1 --branch "${TR_TAG}" https://github.com/TrunkRecorder/trunk-recorder.git /tr \
 && test "$(git -C /tr rev-parse HEAD)" = "${TR_COMMIT}"
COPY fixture/p25gen_aff.cc /src/fixture/
RUN cd /tr/lib/op25_repeater/lib \
 && g++ -std=c++17 -O2 -w -I. -Iimbe_vocoder -o /p25gen /src/fixture/p25gen_aff.cc imbe_vocoder/*.cc

FROM scratch AS p25gen
COPY --from=p25gen-build /p25gen /

FROM scratch AS so
COPY --from=build /build/libaffiliation_measure.so /

FROM trunk-recorder
COPY --from=build /build/libaffiliation_measure.so /usr/local/lib/trunk-recorder/libaffiliation_measure.so
RUN ldd /usr/local/lib/trunk-recorder/libaffiliation_measure.so | tee /dev/stderr | (! grep -q 'not found')
