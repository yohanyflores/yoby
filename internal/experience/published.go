package experience

// PublishedImage es la imagen de experiencia que usa esta versión de yoby por
// defecto: una versión experience-vN publicada en GHCR, fijada por digest
// (ADR-0016). La actualiza el workflow .github/workflows/experience.yml con un
// PR al crear la etiqueta. Vacía, antes de la primera versión publicada, el
// canal por defecto se comporta como el local.
const PublishedImage = "ghcr.io/yohanyflores/yoby-experience:experience-v6@sha256:2d25ae6a80893f40e52bcf890411f69e439ae62f2cad3c56cc1ceb155c43869f"
