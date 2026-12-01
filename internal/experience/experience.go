package experience

// DefaultImageRef es la referencia local de la imagen de experiencia que espera
// esta versión de yoby. El prefijo localhost/ evita pulls accidentales desde
// registros públicos como Docker Hub.
const DefaultImageRef = "localhost/yoby/experience:dev"

// ContractLabel es la etiqueta con la que la imagen de experiencia declara la
// versión del contrato que cumple con yoby (ADR-0013).
const ContractLabel = "dev.yoby.experience.contract"

// ContractVersion es la versión del contrato de la imagen que espera esta
// versión de yoby. Debe coincidir con el LABEL de experience/Dockerfile.
const ContractVersion = "1"
