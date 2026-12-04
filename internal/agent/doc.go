// Package agent es el núcleo puro de los agentes de código (ADR-0015): las
// definiciones incorporadas y las del catálogo, el plan de instalación y
// actualización, el de Node y el render de los envoltorios. No ejecuta nada:
// internal/commands observa el target y aplica sus planes.
package agent
