# Bau-Umgebung für Node-Programme, die nicht auf dem Host gebaut werden können (Host neuer als die Image-Basis, glibc).
# Dieselbe Basis wie die Container-Pakete, siehe build-inside.sh.
FROM docker.io/library/debian:trixie-slim@sha256:353279db7fe205451ab3aaf24621c31ce51c344b72fc8a1e9e8003dc03833747
ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates curl git zip unzip tar build-essential pkg-config cmake ninja-build bison flex clang libclang-dev perl \
      libssl-dev libunwind-dev libdw-dev \
      libgstreamer1.0-dev libgstreamer-plugins-base1.0-dev libgstreamer-plugins-bad1.0-dev \
    && rm -rf /var/lib/apt/lists/*
ENV RUSTUP_HOME=/opt/rustup CARGO_HOME=/opt/cargo PATH=/opt/cargo/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
RUN curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs | sh -s -- -y --profile minimal --default-toolchain 1.97.0 --no-modify-path
