# Build on the server's architecture (arm64 or amd64). No Q2 firmware changes.
ARG ENCORE_IMAGE=ghcr.io/applied-chaos/encore:latest
FROM debian:trixie-slim AS snapserver-build
RUN apt-get update && apt-get install -y --no-install-recommends \
    build-essential cmake pkg-config curl ca-certificates patch \
    libboost-dev libasound2-dev libavahi-client-dev libexpat1-dev libflac-dev \
    libogg-dev libopus-dev libpipewire-0.3-dev libsoxr-dev libssl-dev libvorbis-dev \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /src
# Snapcast v0.35.0, pinned to the release commit and archive checksum.
RUN curl -fsSL https://codeload.github.com/snapcast/snapcast/tar.gz/f12373479243e93a97237592d6a3703539ec41d5 -o source.tar.gz \
    && echo 'b5295991634fa8469486777c5eb7ad4c69b634e0ca1665160e67aa6cfcaef85c  source.tar.gz' | sha256sum -c - \
    && tar -xzf source.tar.gz --strip-components=1 && rm source.tar.gz
COPY snapcast-pipewire-24.patch /src/
RUN patch --batch --fuzz=0 -p1 < snapcast-pipewire-24.patch \
    && cmake -S . -B build -DCMAKE_BUILD_TYPE=Release \
       -DBUILD_CLIENT=OFF -DBUILD_WITH_PIPEWIRE=ON -DBUILD_TESTS=OFF \
       -DREVISION=f1237347-q2-pipewire24 \
    && cmake --build build --target snapserver --parallel 2

FROM ${ENCORE_IMAGE}
COPY --from=snapserver-build /src/bin/snapserver /usr/bin/snapserver
COPY 30-snapify-clock.conf /etc/pipewire/pipewire.conf.d/30-snapify-clock.conf
COPY soloist-sink.conf /etc/pipewire/pipewire.conf.d/10-soloist-sink.conf
COPY stream16/ /etc/s6-overlay/s6-rc.d/snapify16/
COPY stream16.bundle /etc/s6-overlay/user-bundles.d/user/contents.d/snapify16
COPY snapserver16.conf /etc/snapserver16.conf
LABEL io.snapify.snapcast-source="f12373479243e93a97237592d6a3703539ec41d5" \
      io.snapify.snapcast-patch="pipewire-s24-32-v1" \
      io.snapify.audio-profile="44100:24:2"
RUN /usr/bin/snapserver --version && ldd /usr/bin/snapserver \
    && ! ldd /usr/bin/snapserver | grep -q 'not found'
RUN mkdir -p /usr/local/share/snapify \
    && sha256sum /usr/bin/snapserver > /usr/local/share/snapify/snapserver.sha256 \
    && chmod 755 /etc/s6-overlay/s6-rc.d/snapify16/run
