# Imagen mínima de experiencia de yoby (H2b; entrypoint y contrato desde H2c,
# ADR-0013; mise y sus capas desde H3a, ADR-0014).
# Base fijada por digest y herramientas fijadas por versión y checksum.
FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0

ARG TARGETARCH
ARG ZELLIJ_VERSION=0.46.1
ARG ZELLIJ_SHA256_AMD64=1633211357c236053b51d1ae6415c23f7ff71aaae8e087315e499ceca1b17fa4
ARG ZELLIJ_SHA256_ARM64=5371af1eae34a22da0fdc0a2d4c4bff648e3e75345adb341f14d93d678487c5c
ARG MISE_VERSION=2026.12.1
ARG MISE_SHA256_AMD64=3822b45c6ac4dae866fcda0f1f3ab605261a76f9d36e9b5905c411d429a59fee
ARG MISE_SHA256_ARM64=b38b571090efbb9058e5048c77e41c092e79daf777afa43c2041e052eeb6924e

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
        amd64) zj_arch="x86_64"; zj_sha="$ZELLIJ_SHA256_AMD64"; mise_arch="x64"; mise_sha="$MISE_SHA256_AMD64" ;; \
        arm64) zj_arch="aarch64"; zj_sha="$ZELLIJ_SHA256_ARM64"; mise_arch="arm64"; mise_sha="$MISE_SHA256_ARM64" ;; \
        *) echo "Arquitectura no soportada: $arch" >&2; exit 1 ;; \
    esac; \
    curl -fsSL -o /tmp/zellij.tar.gz \
        "https://github.com/zellij-org/zellij/releases/download/v${ZELLIJ_VERSION}/zellij-${zj_arch}-unknown-linux-musl.tar.gz"; \
    echo "${zj_sha}  /tmp/zellij.tar.gz" | sha256sum -c -; \
    tar -xzf /tmp/zellij.tar.gz -C /usr/local/bin zellij; \
    chmod 0755 /usr/local/bin/zellij; \
    rm -f /tmp/zellij.tar.gz; \
    curl -fsSL -o /usr/local/bin/mise \
        "https://github.com/jdx/mise/releases/download/v${MISE_VERSION}/mise-v${MISE_VERSION}-linux-${mise_arch}-musl"; \
    echo "${mise_sha}  /usr/local/bin/mise" | sha256sum -c -; \
    chmod 0755 /usr/local/bin/mise; \
    DEBIAN_FRONTEND=noninteractive apt-get purge -y --auto-remove curl; \
    rm -rf /var/lib/apt/lists/*

# Usuario no root con bash como shell y guardado inmediato del historial en HISTFILE.
RUN set -eux; \
    groupadd -g 1000 yoby; \
    useradd -u 1000 -g 1000 -m -s /bin/bash yoby; \
    printf '\n# yoby: guardar cada comando en HISTFILE al ejecutarse\nHISTSIZE=100000\nHISTFILESIZE=100000\nshopt -s histappend\nPROMPT_COMMAND="${PROMPT_COMMAND:+${PROMPT_COMMAND}; }history -a"\n' >> /etc/bash.bashrc; \
    sed -i '/^HISTSIZE=/d; /^HISTFILESIZE=/d' /home/yoby/.bashrc; \
    printf '\n# yoby: capas de mise (ADR-0014)\neval "$(mise activate bash)"\n' >> /etc/bash.bashrc; \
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
        /etc/mise \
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
# Capa de la experiencia. Las herramientas y los dotfiles por defecto llegan con
# la imagen completa (H3b).
COPY --chmod=0644 mise/config.toml /etc/mise/config.toml

ENV ZELLIJ_CONFIG_FILE=/etc/yoby/zellij/config.kdl

# Entorno de mise (ADR-0014), parte del contrato. Debe coincidir con
# experience.MiseEnv. Las rutas se separan con `:`; mise no lee
# ignored_config_paths desde /etc/mise/config.toml.
ENV MISE_IGNORED_CONFIG_PATHS=/workspace/repositories:/workspace/lanes
ENV MISE_TASK_DISABLE_PATHS=/workspace/repositories:/workspace/lanes
ENV MISE_TRUSTED_CONFIG_PATHS=/workspace/.mise
ENV MISE_AUTO_INSTALL=false
ENV MISE_EXEC_AUTO_INSTALL=false
ENV MISE_NOT_FOUND_AUTO_INSTALL=false
ENV MISE_TASK_RUN_AUTO_INSTALL=false

# Versión del contrato entre yoby y esta imagen (ADR-0013 y ADR-0014). Debe
# coincidir con experience.ContractVersion; cambiar el contrato exige subirla.
LABEL dev.yoby.experience.contract="2"
# Herramientas que fija la experiencia, separadas por comas (ADR-0014). El
# perfil no puede redeclararlas.
LABEL dev.yoby.experience.tools="git,mise,zellij"

# El entrypoint arranca como root para ajustar el UID y el GID de `yoby`;
# yoby lanza los procesos del usuario con `docker exec --user yoby`.
USER root
WORKDIR /workspace
ENTRYPOINT ["/usr/local/bin/yoby-entrypoint"]
