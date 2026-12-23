package local

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"unicode/utf8"
)

// Credenciales de los agentes con cuentas (ADR-0036). Aquí está todo lo que
// conoce la forma de esos archivos, que los proveedores no documentan. Los
// escribe el contenedor: nada de su contenido sale de este paquete salvo la
// huella de la identidad, y los errores son mensajes fijos.

// AgentSessionState es lo que hay en la credencial en uso de un agente.
type AgentSessionState string

const (
	AgentSessionNone     AgentSessionState = "none"
	AgentSessionComplete AgentSessionState = "complete"
	// AgentSessionUnsupported: una clave de API u otro tipo de credencial.
	AgentSessionUnsupported AgentSessionState = "unsupported"
	// AgentSessionInvalid: incompleta o ilegible.
	AgentSessionInvalid AgentSessionState = "invalid"
)

const (
	claudeAgent = "claude"
	codexAgent  = "codex"
	// claudeOAuthKey tiene la sesión de Claude, y claudeLabelKey, en
	// claudeStateFile, lo que Claude muestra como cuenta.
	claudeOAuthKey  = "claudeAiOauth"
	claudeLabelKey  = "oauthAccount"
	claudeStateFile = ".claude.json"
	codexAuthClaim  = "https://api.openai.com/auth"
)

// credentialKind describe la credencial de un agente.
type credentialKind struct {
	// file es el archivo, en la carpeta del agente del perfil.
	file string
	// keys son las claves de la cuenta; nil, el archivo entero.
	keys []string
	// inspect reconoce la sesión y, si está completa, su identidad.
	inspect func(jsonObject) (AgentSessionState, accountIdentity)
}

// accountIdentity son los dos identificadores que distinguen una cuenta: en
// Claude, la cuenta y la organización; en Codex, la cuenta y el usuario.
type accountIdentity [2]string

var credentialKinds = map[string]credentialKind{
	claudeAgent: {file: ".credentials.json", keys: []string{claudeOAuthKey, "trustedDeviceToken"}, inspect: inspectClaude},
	codexAgent:  {file: "auth.json", inspect: inspectCodex},
}

// fingerprint es la huella de una identidad: lo único que sale del target.
func fingerprint(agent string, id accountIdentity) string {
	data, _ := json.Marshal([]string{agent, id[0], id[1]})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func inspectClaude(o jsonObject) (AgentSessionState, accountIdentity) {
	raw, ok := o.get(claudeOAuthKey)
	if !ok {
		return AgentSessionNone, accountIdentity{}
	}
	oauth, err := parseJSONObject(raw)
	if err != nil {
		return AgentSessionInvalid, accountIdentity{}
	}
	id := accountIdentity{oauth.text("accountUuid"), oauth.text("organizationUuid")}
	if id[0] == "" || id[1] == "" || oauth.text("accessToken") == "" || oauth.text("refreshToken") == "" {
		return AgentSessionInvalid, accountIdentity{}
	}
	return AgentSessionComplete, id
}

func inspectCodex(o jsonObject) (AgentSessionState, accountIdentity) {
	raw, ok := o.get("tokens")
	if !ok {
		for _, f := range o {
			// Lo único que no es una credencial.
			if f.key == "auth_mode" || f.key == "last_refresh" {
				continue
			}
			if v, ok := o.get(f.key); ok && string(v) != `""` {
				return AgentSessionUnsupported, accountIdentity{}
			}
		}
		return AgentSessionNone, accountIdentity{}
	}
	tokens, err := parseJSONObject(raw)
	if err != nil {
		return AgentSessionInvalid, accountIdentity{}
	}
	id := accountIdentity{tokens.text("account_id"), codexUser(tokens.text("id_token"))}
	if id[0] == "" || id[1] == "" || tokens.text("access_token") == "" || tokens.text("refresh_token") == "" {
		return AgentSessionInvalid, accountIdentity{}
	}
	return AgentSessionComplete, id
}

// codexUser lee el usuario del id_token, un JWT, sin comprobar su firma: solo
// sirve para distinguir cuentas.
func codexUser(token string) string {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return ""
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return ""
	}
	claims, err := parseJSONObject(payload)
	if err != nil {
		return ""
	}
	raw, _ := claims.get(codexAuthClaim)
	auth, err := parseJSONObject(raw)
	if err != nil {
		return ""
	}
	if user := auth.text("chatgpt_user_id"); user != "" {
		return user
	}
	return auth.text("user_id")
}

// split separa una credencial en lo que es de la cuenta y el resto.
func (k credentialKind) split(o jsonObject) (account, rest jsonObject) {
	if k.keys == nil {
		return o, nil
	}
	for _, f := range o {
		if slices.Contains(k.keys, f.key) {
			account = append(account, f)
		} else {
			rest = append(rest, f)
		}
	}
	return account, rest
}

// storedAccount es el contenido de una cuenta guardada.
type storedAccount struct {
	credential jsonObject
	identity   accountIdentity
	// label es el oauthAccount de Claude, si se pudo guardar.
	label json.RawMessage
}

const storedCredentialKey = "credential"

func (a storedAccount) encode() []byte {
	o := jsonObject{{storedCredentialKey, a.credential.encode()}}
	if a.label != nil {
		o = o.set(claudeLabelKey, a.label)
	}
	return o.encode()
}

// parseStoredAccount lee una cuenta guardada; ok es false si está dañada.
func (k credentialKind) parseStoredAccount(data []byte) (storedAccount, bool) {
	o, err := parseJSONObject(data)
	if err != nil {
		return storedAccount{}, false
	}
	raw, _ := o.get(storedCredentialKey)
	cred, err := parseJSONObject(raw)
	if err != nil {
		return storedAccount{}, false
	}
	state, id := k.inspect(cred)
	if state != AgentSessionComplete {
		return storedAccount{}, false
	}
	a := storedAccount{credential: cred, identity: id}
	if label, ok := o.get(claudeLabelKey); ok && labelMatches(label, id) {
		a.label = label
	}
	return a, true
}

// labelMatches dice si un oauthAccount es de la identidad id.
func labelMatches(label json.RawMessage, id accountIdentity) bool {
	o, err := parseJSONObject(label)
	return err == nil && id == accountIdentity{o.text("accountUuid"), o.text("organizationUuid")}
}

// jsonObject es un objeto JSON que conserva el orden y el texto exacto de los
// valores: yoby cambia unas claves de un archivo ajeno sin tocar las demás.
type jsonObject []jsonField

type jsonField struct {
	key string
	raw json.RawMessage
}

var errNotJSONObject = errors.New("no es un objeto JSON")

// parseJSONObject rechaza lo que no es UTF-8: encoding/json lo aceptaría
// cambiando los bytes, y el valor sin cambiar seguiría dañado.
func parseJSONObject(data []byte) (jsonObject, error) {
	if !utf8.Valid(data) {
		return nil, errNotJSONObject
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, errNotJSONObject
	}
	o := jsonObject{}
	for dec.More() {
		t, err := dec.Token()
		key, ok := t.(string)
		if err != nil || !ok {
			return nil, errNotJSONObject
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, errNotJSONObject
		}
		o = append(o, jsonField{key, raw})
	}
	if _, err := dec.Token(); err != nil {
		return nil, errNotJSONObject
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errNotJSONObject
	}
	return o, nil
}

// get devuelve el valor de key. Si se repite vale el último, como para los
// agentes, y null es como no tenerlo.
func (o jsonObject) get(key string) (json.RawMessage, bool) {
	for i := len(o) - 1; i >= 0; i-- {
		if o[i].key == key {
			return o[i].raw, string(o[i].raw) != "null"
		}
	}
	return nil, false
}

// text devuelve el texto de key, o vacío si falta, no es un texto o está dañado
// (un escape como \ud800 suelto se lee como U+FFFD).
func (o jsonObject) text(key string) string {
	raw, ok := o.get(key)
	if !ok {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) != nil || strings.ContainsRune(s, utf8.RuneError) {
		return ""
	}
	return s
}

// set devuelve una copia con key = raw, en el lugar que tenía o al final.
func (o jsonObject) set(key string, raw json.RawMessage) jsonObject {
	out := make(jsonObject, 0, len(o)+1)
	done := false
	for _, f := range o {
		if f.key != key {
			out = append(out, f)
		} else if !done {
			out = append(out, jsonField{key, raw})
			done = true
		}
	}
	if !done {
		out = append(out, jsonField{key, raw})
	}
	return out
}

func (o jsonObject) encode() []byte {
	if len(o) == 0 {
		return []byte("{}")
	}
	var b bytes.Buffer
	b.WriteByte('{')
	for i, f := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString("\n  ")
		key, _ := json.Marshal(f.key)
		b.Write(key)
		b.WriteString(": ")
		b.Write(f.raw)
	}
	b.WriteString("\n}")
	return b.Bytes()
}
