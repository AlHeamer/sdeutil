FROM alpine:latest AS builder
ARG VERSION

RUN apk --no-cache upgrade \
    && apk add --no-cache \
    build-base \
    ca-certificates \
    cmake \
    curl \
    git \
    jemalloc-dev \
    linux-headers \
    loksh \
    openssl-dev \
    vim \
    zlib-dev

RUN git clone --depth 1 -b v${VERSION} https://github.com/google/flatbuffers.git \
    && cd flatbuffers \
    && mkdir build \
    && cd build \
    && cmake \
        -DCMAKE_BUILD_TYPE=Release \
        -DCMAKE_INSTALL_LIBDIR=lib \
        -DCMAKE_INSTALL_PREFIX=/opt/local \
        -DFLATBUFFERS_BUILD_CPP17=ON \
        -DFLATBUFFERS_BUILD_TESTS=OFF \
        -DFLATBUFFERS_ENABLE_PCH=ON \
        .. \
    && make -j$(nproc) flatc \
    && make install

FROM alpine:latest AS runner
RUN apk add --no-cache libstdc++ sed
COPY --from=builder /opt/local /local
WORKDIR /opt
