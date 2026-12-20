package experience

// PublishedImage es la imagen de experiencia que usa esta versión de yoby por
// defecto: una versión experience-vN publicada en GHCR, fijada por digest
// (ADR-0016). La actualiza el workflow .github/workflows/experience.yml con un
// PR al crear la etiqueta. Vacía, antes de la primera versión publicada, el
// canal por defecto se comporta como el local.
const PublishedImage = "ghcr.io/yohanyflores/yoby-experience:experience-v3@sha256:0ebf3ce09271fa2a5f92c2b4ea47ebfb27732787a10842fdc058a2574b6476df"
