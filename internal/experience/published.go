package experience

// PublishedImage es la imagen de experiencia que usa esta versión de yoby por
// defecto: una versión experience-vN publicada en GHCR, fijada por digest
// (ADR-0016). La actualiza el workflow .github/workflows/experience.yml con un
// PR al crear la etiqueta. Vacía, antes de la primera versión publicada, el
// canal por defecto se comporta como el local.
const PublishedImage = "ghcr.io/yohanyflores/yoby-experience:experience-v1@sha256:14976d1ab33cafb0f417e69c9cf73fa0bed7621734fd9e1df5f9e5661ee0e75e"
