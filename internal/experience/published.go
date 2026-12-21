package experience

// PublishedImage es la imagen de experiencia que usa esta versión de yoby por
// defecto: una versión experience-vN publicada en GHCR, fijada por digest
// (ADR-0016). La actualiza el workflow .github/workflows/experience.yml con un
// PR al crear la etiqueta. Vacía, antes de la primera versión publicada, el
// canal por defecto se comporta como el local.
const PublishedImage = "ghcr.io/yohanyflores/yoby-experience:experience-v4@sha256:7acb1c80baf75d297b51dbb3b355afc019e8a5aade8f83f827a97226c19ea497"
