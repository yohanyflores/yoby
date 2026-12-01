# Imagen mínima de experiencia de yoby (H2b; entrypoint y contrato desde H2c, ADR-0013).
# Base fijada por digest y herramientas fijadas por versión y checksum.
FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0

ARG TARGETARCH
ARG ZELLIJ_VERSION=0.46.1
ARG ZELLIJ_SHA256_AMD64=1633211357c236053b51d1ae6415c23f7ff71aaae8e087315e499ceca1b17fa4
ARG ZELLIJ_SHA256_ARM64=5371af1eae34a22da0fdc0a2d4c4bff648e3e75345adb341f14d93d678487c5c

RUN set -eux; \
    apt-get update; \
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
        bash \
        ca-certificates \
        curl \
        git \
        openssh-client; \
    arch="${TARGETARCH:-$(dpkg --print-architecture)}"; \
    case "$arch" in \
        amd64) zj_arch="x86_64"; zj_sha="$ZELLIJ_SHA256_AMD64" ;; \
        arm64) zj_arch="aarch64"; zj_sha="$ZELLIJ_SHA256_ARM64" ;; \
        *) echo "Arquitectura no soportada: $arch" >&2; exit 1 ;; \
    esac; \
    curl -fsSL -o /tmp/zellij.tar.gz \
        "https://github.com/zellij-org/zellij/releases/download/v${ZELLIJ_VERSION}/zellij-${zj_arch}-unknown-linux-musl.tar.gz"; \
    echo "${zj_sha}  /tmp/zellij.tar.gz" | sha256sum -c -; \
    tar -xzf /tmp/zellij.tar.gz -C /usr/local/bin zellij; \
    chmod 0755 /usr/local/bin/zellij; \
    rm -f /tmp/zellij.tar.gz; \
    DEBIAN_FRONTEND=noninteractive apt-get purge -y --auto-remove curl; \
    rm -rf /var/lib/apt/lists/*

# Usuario no root con bash como shell y guardado inmediato del historial en HISTFILE.
RUN set -eux; \
    groupadd -g 1000 yoby; \
    useradd -u 1000 -g 1000 -m -s /bin/bash yoby; \
    printf '\n# yoby: guardar cada comando en HISTFILE al ejecutarse\nHISTSIZE=100000\nHISTFILESIZE=100000\nshopt -s histappend\nPROMPT_COMMAND="${PROMPT_COMMAND:+${PROMPT_COMMAND}; }history -a"\n' >> /etc/bash.bashrc; \
    sed -i '/^HISTSIZE=/d; /^HISTFILESIZE=/d' /home/yoby/.bashrc; \
    mkdir -p \
        /workspace/repositories \
        /workspace/inbox \
        /workspace/sandbox \
        /workspace/.mise \
        /persistent/state \
        /persistent/identities \
        /run/yoby/agent \
        /opt/yoby/bin \
        /etc/yoby/zellij \
        /home/yoby/.config/mise \
        /home/yoby/.local/share/mise \
        /home/yoby/.local/share/yoby/agents; \
    chown -R yoby:yoby \
        /workspace \
        /persistent \
        /run/yoby \
        /opt/yoby \
        /home/yoby/.config \
        /home/yoby/.local

COPY --chmod=0644 zellij/config.kdl /etc/yoby/zellij/config.kdl
COPY --chmod=0755 entrypoint.sh /usr/local/bin/yoby-entrypoint

ENV ZELLIJ_CONFIG_FILE=/etc/yoby/zellij/config.kdl

# Versión del contrato entre yoby y esta imagen (ADR-0013). Debe coincidir con
# experience.ContractVersion; cambiar el contrato exige subirla.
LABEL dev.yoby.experience.contract="1"

# El entrypoint arranca como root para ajustar el UID y el GID de `yoby`;
# yoby lanza los procesos del usuario con `docker exec --user yoby`.
USER root
WORKDIR /workspace
ENTRYPOINT ["/usr/local/bin/yoby-entrypoint"]
