# Imagen de experiencia de yoby: entrypoint y contrato desde H2c (ADR-0013),
# mise y sus capas desde H3a (ADR-0014), herramientas, shell y defaults desde
# H3b (ADR-0016).
# Base fijada por digest y herramientas fijadas por versión y checksum.

# uv solo existe durante la construcción: instala las aplicaciones de Python y
# no queda en la imagen.
FROM ghcr.io/astral-sh/uv:0.13.12@sha256:9a080616fc96583cc7014041433121eec66b0e00d255a25b4d9ba81397716fbb AS uv

FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0

ARG TARGETARCH
ARG GIT_BACKPORTS_SNAPSHOT=20261206T024035Z
ARG GIT_VERSION=1:2.53.0-1~bpo13+1
ARG ZELLIJ_VERSION=0.46.1
ARG ZELLIJ_SHA256_AMD64=1633211357c236053b51d1ae6415c23f7ff71aaae8e087315e499ceca1b17fa4
ARG ZELLIJ_SHA256_ARM64=5371af1eae34a22da0fdc0a2d4c4bff648e3e75345adb341f14d93d678487c5c
ARG MISE_VERSION=2026.12.1
ARG MISE_SHA256_AMD64=3822b45c6ac4dae866fcda0f1f3ab605261a76f9d36e9b5905c411d429a59fee
ARG MISE_SHA256_ARM64=b38b571090efbb9058e5048c77e41c092e79daf777afa43c2041e052eeb6924e

# Lo básico del sistema (ADR-0016). curl se queda: lo usan los instaladores
# oficiales de los agentes (ADR-0015). libatomic1 la necesitan los binarios de
# Node desde la 26, el de los agentes y el que fije un proyecto con mise.
# Git >= 2.48 (ADR-0017) se fija desde un snapshot fechado y firmado de
# trixie-backports; el snapshot solo se usa para git y git-man (NotAutomatic)
# y se retira antes de cerrar la capa.
# xterm-ghostty no está en Debian: se
# compila desde la entrada ghostty de ncurses-term (la primera línea de
# infocmp es un comentario).
# chafa, ffmpeg, 7zip (comando 7z) y poppler-utils son las previsualizaciones
# de yazi (ADR-0025). en_US.UTF-8 queda generado, pero LANG sigue en C.UTF-8.
# gcc y libc6-dev son el compilador de C con su biblioteca estándar: los usan
# nvim-treesitter y otras herramientas que compilan al instalar.
# socat es el puente de yoby forward para las apps que escuchan solo en
# localhost dentro del contenedor (ADR-0030).
RUN set -eux; \
    apt-get update; \
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
        7zip \
        bash \
        ca-certificates \
        chafa \
        curl \
        ffmpeg \
        file \
        gcc \
        kitty-terminfo \
        less \
        libatomic1 \
        libc6-dev \
        locales \
        ncurses-term \
        openssh-client \
        poppler-utils \
        procps \
        python3 \
        socat \
        sqlite3 \
        unzip \
        xz-utils \
        zstd; \
    sed -i 's/^# *\(en_US\.UTF-8 UTF-8\)$/\1/' /etc/locale.gen; \
    grep -qx 'en_US.UTF-8 UTF-8' /etc/locale.gen; \
    locale-gen; \
    printf '%s\n' \
        'Types: deb' \
        "URIs: https://snapshot.debian.org/archive/debian/${GIT_BACKPORTS_SNAPSHOT}/" \
        'Suites: trixie-backports' \
        'Components: main' \
        'Signed-By: /usr/share/keyrings/debian-archive-keyring.gpg' \
        'Check-Valid-Until: no' \
        > /etc/apt/sources.list.d/trixie-backports-snapshot.sources; \
    apt-get update; \
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
        "git=${GIT_VERSION}" \
        "git-man=${GIT_VERSION}"; \
    rm -f /etc/apt/sources.list.d/trixie-backports-snapshot.sources; \
    infocmp -x ghostty | sed 's/^ghostty|/xterm-ghostty|/' | tic -x -; \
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
    rm -rf /var/lib/apt/lists/*

ENV LANG=C.UTF-8

# Usuario no root con bash como shell y guardado inmediato del historial en HISTFILE.
# El home y los padres de ~/.local/share/yoby/agents quedan en 0755: los
# contenedores efímeros de yoby corren con el UID del usuario del target, sin
# ajustar el de la imagen, y tienen que atravesarlos (ADR-0016).
# Las cuatro bases de las carpetas persistentes del perfil existen con el
# usuario del contenedor, para que sus montajes no creen padres como root
# (ADR-0026). /etc/yoby/git es el punto de montaje de la identidad de git, que
# /etc/gitconfig incluye; git ignora el include si el archivo no existe
# (ADR-0027).
RUN set -eux; \
    groupadd -g 1000 yoby; \
    useradd -u 1000 -g 1000 -m -s /bin/bash yoby; \
    printf '\n# yoby: guardar cada comando en HISTFILE al ejecutarse\nHISTSIZE=100000\nHISTFILESIZE=100000\nshopt -s histappend\nPROMPT_COMMAND="${PROMPT_COMMAND:+${PROMPT_COMMAND}; }history -a"\n' >> /etc/bash.bashrc; \
    sed -i '/^HISTSIZE=/d; /^HISTFILESIZE=/d' /home/yoby/.bashrc; \
    printf '\n# yoby: capas de mise (ADR-0014)\neval "$(mise activate bash)"\n' >> /etc/bash.bashrc; \
    printf '\n# yoby: shell de la experiencia (ADR-0016)\n. /etc/yoby/shell/init.bash\n' >> /etc/bash.bashrc; \
    mkdir -p \
        /workspace/repositories \
        /workspace/lanes \
        /workspace/worktrees \
        /workspace/inbox \
        /workspace/sandbox \
        /workspace/.mise \
        /persistent/state \
        /persistent/identities \
        /run/yoby/agent \
        /opt/yoby/bin \
        /etc/yoby/zellij \
        /etc/yoby/shell \
        /etc/fish/conf.d \
        /etc/mise \
        /etc/mise/dotfiles \
        /etc/yoby/git \
        /home/yoby/.config/mise \
        /home/yoby/.local/share/mise \
        /home/yoby/.local/share/yoby/agents \
        /home/yoby/.local/state \
        /home/yoby/.cache; \
    printf '[include]\n\tpath = /etc/yoby/git/config\n' > /etc/gitconfig; \
    chown -R yoby:yoby \
        /workspace \
        /persistent \
        /run/yoby \
        /opt/yoby \
        /home/yoby/.config \
        /home/yoby/.local \
        /home/yoby/.cache; \
    chmod 0755 \
        /home/yoby \
        /home/yoby/.local \
        /home/yoby/.local/share \
        /home/yoby/.local/share/yoby

# Herramientas de la experiencia (ADR-0016): versión y checksum de cada una
# para las dos arquitecturas en mise.lock (experience/lock.sh). Se instalan en
# /usr/local/share/mise/installs, fuera del ~/.local/share/mise que tapa el
# montaje de user/mise/.
# fish queda además en el PATH del sistema, sin activar mise, para que zellij
# pueda abrirlo como default_shell (ADR-0025). El enlace apunta a la versión
# fijada y se rehace en cada construcción.
COPY --chmod=0644 mise/mise.lock /etc/mise/mise.lock
COPY --chmod=0644 mise/config.toml /etc/mise/config.toml
RUN set -eux; \
    cd /; \
    mise install --system --locked; \
    ln -s "$(mise which fish)" /usr/local/bin/fish; \
    /usr/local/bin/fish --version; \
    rm -rf /root/.cache /root/.local/state /tmp/*

# Aplicaciones de Python (ADR-0016): un entorno propio por aplicación sobre el
# python3 de Debian, con los hashes de todas sus dependencias y solo wheels
# (nada se compila al instalar). experience/python/<app>.txt sale de
# `uv pip compile --universal --generate-hashes` (experience/lock.sh).
RUN --mount=type=bind,from=uv,source=/uv,target=/usr/local/bin/uv \
    --mount=type=bind,source=python,target=/tmp/python \
    set -eux; \
    for app in posting harlequin; do \
        uv venv --python /usr/bin/python3 "/opt/yoby/python/$app"; \
        UV_CACHE_DIR=/tmp/uv-cache uv pip install \
            --python "/opt/yoby/python/$app/bin/python" \
            --require-hashes --only-binary :all: --compile-bytecode \
            -r "/tmp/python/$app.txt"; \
        ln -s "/opt/yoby/python/$app/bin/$app" "/usr/local/bin/$app"; \
    done; \
    rm -rf /tmp/uv-cache

COPY --chmod=0644 zellij/config.kdl /etc/yoby/zellij/config.kdl
COPY --chmod=0755 entrypoint.sh /usr/local/bin/yoby-entrypoint
COPY --chmod=0755 yoby-editor.sh /usr/local/bin/yoby-editor
COPY --chmod=0644 shell/init.bash /etc/yoby/shell/init.bash
COPY --chmod=0644 shell/yoby.fish /etc/fish/conf.d/yoby.fish
# Fuentes de los defaults de la experiencia: /etc/mise/config.toml los aplica
# con merge = "missing", así que solo completan las claves que faltan.
COPY --chmod=0644 mise/dotfiles/ /etc/mise/dotfiles/

ENV ZELLIJ_CONFIG_FILE=/etc/yoby/zellij/config.kdl

# Editor por defecto (ADR-0034), para lo que corre sin mise activado. Un EDITOR
# de las capas de mise lo reemplaza en las shells.
ENV EDITOR=yoby-editor

# Envoltorios de los agentes (ADR-0015), parte del contrato: user/agents/ se
# monta en ~/.local/share/yoby/agents.
ENV PATH=/home/yoby/.local/share/yoby/agents/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin

# Entorno de mise (ADR-0014), parte del contrato. Debe coincidir con
# experience.MiseEnv. Las rutas se separan con `:`; mise no lee
# ignored_config_paths desde /etc/mise/config.toml.
ENV MISE_IGNORED_CONFIG_PATHS=/workspace/repositories:/workspace/lanes:/workspace/worktrees
ENV MISE_TASK_DISABLE_PATHS=/workspace/repositories:/workspace/lanes:/workspace/worktrees
ENV MISE_TRUSTED_CONFIG_PATHS=/workspace/.mise
ENV MISE_AUTO_INSTALL=false
ENV MISE_EXEC_AUTO_INSTALL=false
ENV MISE_NOT_FOUND_AUTO_INSTALL=false
ENV MISE_TASK_RUN_AUTO_INSTALL=false

# Versión del contrato entre yoby y esta imagen (ADR-0013, ADR-0014 y ADR-0016).
# Debe coincidir con experience.ContractVersion; cambiar el contrato exige subirla.
LABEL dev.yoby.experience.contract="3"
# Herramientas que fija la experiencia, separadas por comas (ADR-0014 y
# ADR-0016): las claves de [tools] de mise/config.toml, más git, mise, zellij y
# las aplicaciones de Python. El perfil no puede redeclararlas.
LABEL dev.yoby.experience.tools="ast-grep,atac,atuin,bat,btop,csvlens,delta,difftastic,direnv,dua,eza,fd,fish,fx,fzf,git,gitleaks,glow,gomplate,gum,harlequin,hurl,hyperfine,jnv,jq,just,lazygit,lazysql,lnav,micro,mise,neovim,posting,resvg,ripgrep,shellcheck,shfmt,slumber,starship,watchexec,xh,yazi,yq,zellij,zoxide"
# Archivos del home a los que la experiencia aplica defaults, separados por
# comas (ADR-0016). El perfil no puede reemplazarlos por completo.
LABEL dev.yoby.experience.dotfiles="~/.config/atuin/config.toml,~/.config/lazygit/config.yml,~/.config/starship.toml"
# Capacidad de worktrees relativos (Git >= 2.48, ADR-0017). Las imágenes
# anteriores sin esta etiqueta siguen sirviendo para workspaces sin repos en
# formato relativo.
LABEL dev.yoby.experience.relative-worktrees="true"
# Bases del home que la imagen prepara para las carpetas persistentes del
# perfil (ADR-0026) e identidad de git incluida desde /etc/gitconfig
# (ADR-0027). Son opcionales: no cambian el contrato.
LABEL dev.yoby.experience.persist-bases="~/.config,~/.local/share,~/.local/state,~/.cache"
LABEL dev.yoby.experience.git-identity="true"

# El entrypoint arranca como root para ajustar el UID y el GID de `yoby`;
# yoby lanza los procesos del usuario con `docker exec --user yoby`.
USER root
WORKDIR /workspace
ENTRYPOINT ["/usr/local/bin/yoby-entrypoint"]
