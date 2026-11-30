package experience

// DefaultImageRef es la referencia local de la imagen de experiencia que espera
// esta versión de yoby. El prefijo localhost/ evita pulls accidentales desde
// registros públicos como Docker Hub.
const DefaultImageRef = "localhost/yoby/experience:dev"
