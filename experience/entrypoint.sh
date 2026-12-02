#!/bin/bash
# Entrypoint de la imagen de experiencia (contrato con yoby, ADR-0013).
#
# Corre como root. Si YOBY_UID o YOBY_GID difieren de los IDs del usuario
# `yoby`, los ajusta y le da la propiedad del home y de los padres de los
# puntos de montaje, sin tocar nunca un punto de montaje ni lo que tiene
# dentro. Al terminar crea /run/yoby/ready, que es lo que comprueba el
# healthcheck de la configuración generada por yoby.
set -euo pipefail

readonly user=yoby
readonly ready=/run/yoby/ready
readonly roots=(/home/yoby /workspace /persistent /run/yoby /opt/yoby)

rm -f "$ready"

old_uid=$(id -u "$user")
old_gid=$(id -g "$user")
new_uid=${YOBY_UID:-$old_uid}
new_gid=${YOBY_GID:-$old_gid}

for v in "$new_uid" "$new_gid"; do
    if ! [[ $v =~ ^[0-9]+$ ]]; then
        echo "yoby-entrypoint: YOBY_UID y YOBY_GID deben ser números (recibido: \"$v\")" >&2
        exit 1
    fi
done

# Expresión de find que poda cada punto de montaje del contenedor.
# /proc/self/mountinfo escapa en octal el espacio, el tab, el salto de línea y
# la barra invertida; -path interpreta su argumento como patrón, así que se
# escapan también los metacaracteres de glob.
prune_mounts() {
    local mp
    while IFS= read -r mp; do
        mp=$(printf '%b' "$mp")
        mp=${mp//\\/\\\\}
        mp=${mp//\*/\\*}
        mp=${mp//\?/\\?}
        mp=${mp//\[/\\[}
        prune+=(-path "$mp" -prune -o)
    done < <(awk '{print $5}' /proc/self/mountinfo)
}

if [[ $new_uid != "$old_uid" || $new_gid != "$old_gid" ]]; then
    # Primero los dueños y al final las bases de usuarios: el renombrado de
    # /etc/passwd es el punto de confirmación. Si el arranque se corta antes,
    # el siguiente vuelve a leer los IDs anteriores y retoma el recorrido; si
    # se cortara después, ya no quedaría nada por ajustar.
    prune=()
    prune_mounts
    # Las dos ramas van agrupadas detrás de la poda: el operador `,` tiene menos
    # precedencia que `-o`, y sin el paréntesis exterior la rama del GID se
    # evaluaría también sobre el punto de montaje podado.
    find "${roots[@]}" -xdev "${prune[@]}" \
        \( \( -uid "$old_uid" -exec chown -h "$new_uid" {} + \) , \
           \( -gid "$old_gid" -exec chgrp -h "$new_gid" {} + \) \)

    # Solo las bases de usuarios: `usermod -u/-g` recorrería el home por su
    # cuenta y entraría en los montajes que caen bajo él. `groupmod -g` no
    # cambia el dueño de ningún archivo, pero sí el GID primario de los
    # usuarios del grupo en /etc/passwd. Un corte después de `groupmod` no deja
    # nada roto: si solo cambiaba el GID, ya no queda nada por ajustar; si
    # también cambiaba el UID, el siguiente arranque vuelve a entrar por el
    # UID, salta `groupmod` y termina con el renombrado.
    if [[ $new_gid != "$old_gid" ]]; then
        groupmod -o -g "$new_gid" "$user"
    fi
    awk -F: -v OFS=: -v u="$user" -v uid="$new_uid" -v gid="$new_gid" \
        '$1 == u { $3 = uid; $4 = gid } { print }' /etc/passwd >/etc/passwd.yoby
    chmod 0644 /etc/passwd.yoby
    mv /etc/passwd.yoby /etc/passwd
fi

: >"$ready"
exec sleep infinity
