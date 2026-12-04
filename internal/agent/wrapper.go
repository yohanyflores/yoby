package agent

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
)

// shellQuote escribe s entre comillas simples de POSIX: ningún carácter tiene
// significado especial adentro, y una comilla simple se cierra, se escapa y se
// vuelve a abrir.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// envValue escribe el valor de una variable del envoltorio: cada parte entre
// comillas simples, y {identity} como la variable "$identity".
func envValue(v string) string {
	parts := strings.Split(v, IdentityPlaceholder)
	quoted := make([]string, len(parts))
	for i, p := range parts {
		quoted[i] = shellQuote(p)
	}
	return strings.Join(quoted, `"$identity"`)
}

// RenderWrapper genera el envoltorio de un agente (ADR-0015): un script sh que
// crea la carpeta de la sesión, enlaza las carpetas de links, exporta env,
// antepone el Node de los agentes si lo pide y ejecuta la versión activa con
// los args. Cada valor de la definición va entre comillas simples de POSIX.
func RenderWrapper(d Definition) string {
	var b strings.Builder
	fmt.Fprintf(&b, "#!/bin/sh\n# Envoltorio de %s, generado por yoby (ADR-0015). No editar: yoby lo reescribe.\nset -e\n", d.ID)
	fmt.Fprintf(&b, "if [ -z \"${%s:-}\" ]; then\n  echo %s >&2\n  exit 1\nfi\n",
		IdentityEnv, shellQuote(fmt.Sprintf("yoby: %s no está definida; abre el workspace con `yoby open`", IdentityEnv)))
	fmt.Fprintf(&b, "identity=%s/\"$%s\"/%s\n", shellQuote(ContainerIdentitiesDir), IdentityEnv, shellQuote(d.ID))
	b.WriteString("mkdir -p \"$identity\"\n")

	for _, l := range d.Links {
		// Sin "/" final ni "./": `[ -L ruta/ ]` sigue el enlace, y la carpeta
		// madre de "ruta/" sería la ruta misma.
		l = path.Clean(l)
		src := `"$HOME"/` + shellQuote(l)
		dst := `"$identity"/` + shellQuote(l)
		if dir := path.Dir(l); dir != "." {
			fmt.Fprintf(&b, "mkdir -p \"$HOME\"/%s\n", shellQuote(dir))
		}
		fmt.Fprintf(&b, "mkdir -p %s\n", dst)
		fmt.Fprintf(&b, "if [ -d %s ] && [ ! -L %s ]; then\n  echo %s >&2\n  exit 1\nfi\n", src, src,
			shellQuote(fmt.Sprintf("yoby: ~/%s es una carpeta real; muévela a la sesión del perfil o bórrala para que %s guarde ahí su sesión", l, d.ID)))
		fmt.Fprintf(&b, "ln -sfn %s %s\n", dst, src)
	}

	for _, k := range slices.Sorted(maps.Keys(d.Env)) {
		fmt.Fprintf(&b, "export %s=%s\n", k, envValue(d.Env[k]))
	}
	if d.Node != "" {
		fmt.Fprintf(&b, "PATH=%s:\"$PATH\"\nexport PATH\n", shellQuote(path.Join(containerNodeCurrent(), "bin")))
	}

	fmt.Fprintf(&b, "exec %s", shellQuote(path.Join(containerCurrent(d.ID), d.Bin)))
	for _, a := range d.Args {
		fmt.Fprintf(&b, " %s", shellQuote(a))
	}
	b.WriteString(" \"$@\"\n")
	return b.String()
}
