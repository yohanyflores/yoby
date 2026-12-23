package local

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
)

// claudeCred es una credencial de Claude con tokens reconocibles.
func claudeCred(account, org, mark string) string {
	return fmt.Sprintf(`{"claudeAiOauth":{"accessToken":"at-%[3]s","refreshToken":"rt-%[3]s","expiresAt":17000000000000001,"accountUuid":%[1]q,"organizationUuid":%[2]q},"trustedDeviceToken":"td-%[3]s"}`, account, org, mark)
}

func jwt(payload string) string {
	return "e30." + base64.RawURLEncoding.EncodeToString([]byte(payload)) + ".firma"
}

func codexCred(account, user, mark string) string {
	id := jwt(fmt.Sprintf(`{"email":"x@example.com","https://api.openai.com/auth":{"chatgpt_user_id":%q}}`, user))
	return fmt.Sprintf(`{"auth_mode":"chatgpt","OPENAI_API_KEY":null,"tokens":{"id_token":%q,"access_token":"at-%[2]s","refresh_token":"rt-%[2]s","account_id":%q},"last_refresh":"2026-12-22T00:00:00Z"}`, id, mark, account)
}

func inspectText(t *testing.T, agent, data string) (AgentSessionState, string) {
	t.Helper()
	o, err := parseJSONObject([]byte(data))
	if err != nil {
		return AgentSessionInvalid, ""
	}
	state, id := credentialKinds[agent].inspect(o)
	if state != AgentSessionComplete {
		return state, ""
	}
	return state, fingerprint(agent, id)
}

func TestInspectCredential(t *testing.T) {
	codexWith := func(idToken string) string {
		return fmt.Sprintf(`{"tokens":{"id_token":%q,"access_token":"a","refresh_token":"r","account_id":"acc"}}`, idToken)
	}
	cases := []struct {
		name, agent, data string
		want              AgentSessionState
	}{
		{"claude completa", "claude", claudeCred("u1", "o1", "x"), AgentSessionComplete},
		{"claude sin token de dispositivo", "claude", strings.Replace(claudeCred("u1", "o1", "x"), `,"trustedDeviceToken":"td-x"`, "", 1), AgentSessionComplete},
		{"claude sin sesión", "claude", `{"pluginSecrets":{"a":"b"}}`, AgentSessionNone},
		{"claude vacío", "claude", `{}`, AgentSessionNone},
		{"claude null", "claude", `{"claudeAiOauth":null}`, AgentSessionNone},
		{"claude oauth vacío", "claude", `{"claudeAiOauth":{}}`, AgentSessionInvalid},
		{"claude oauth de otro tipo", "claude", `{"claudeAiOauth":"x"}`, AgentSessionInvalid},
		{"claude con otra mayúscula", "claude", strings.Replace(claudeCred("u1", "o1", "x"), "accessToken", "accesstoken", 1), AgentSessionInvalid},
		{"claude dañado", "claude", claudeCred("u1", "o1", "x")[:40], AgentSessionInvalid},
		{"claude con algo detrás", "claude", claudeCred("u1", "o1", "x") + "{}", AgentSessionInvalid},
		{"claude archivo vacío", "claude", "", AgentSessionInvalid},
		{"claude lista", "claude", "[]", AgentSessionInvalid},

		{"codex completa", "codex", codexCred("acc", "usr", "x"), AgentSessionComplete},
		{"codex con user_id", "codex", codexWith(jwt(`{"https://api.openai.com/auth":{"user_id":"usr"}}`)), AgentSessionComplete},
		{"codex con tokens y clave", "codex", strings.Replace(codexCred("acc", "usr", "x"), `"OPENAI_API_KEY":null`, `"OPENAI_API_KEY":"sk"`, 1), AgentSessionComplete},
		{"codex sin sesión", "codex", `{"auth_mode":"chatgpt","OPENAI_API_KEY":null,"tokens":null,"last_refresh":"x"}`, AgentSessionNone},
		{"codex vacío", "codex", `{}`, AgentSessionNone},
		{"codex clave de API", "codex", `{"auth_mode":"apikey","OPENAI_API_KEY":"sk-1"}`, AgentSessionUnsupported},
		{"codex token personal", "codex", `{"personal_access_token":"pat"}`, AgentSessionUnsupported},
		{"codex nube", "codex", `{"bedrock":{"region":"x"}}`, AgentSessionUnsupported},
		{"codex tokens vacío", "codex", `{"tokens":{}}`, AgentSessionInvalid},
		{"codex id_token sin usuario", "codex", codexWith(jwt(`{"https://api.openai.com/auth":{}}`)), AgentSessionInvalid},
		{"codex id_token sin bloque", "codex", codexWith(jwt(`{"sub":"x"}`)), AgentSessionInvalid},
		{"codex id_token que no es JWT", "codex", codexWith("a.b"), AgentSessionInvalid},
		{"codex id_token ilegible", "codex", codexWith("a.@@.c"), AgentSessionInvalid},
		{"codex dañado", "codex", `{"tokens":`, AgentSessionInvalid},
	}
	// Cada campo obligatorio, ausente y vacío.
	for agent, c := range map[string]struct {
		data   string
		fields map[string]string
	}{
		"claude": {claudeCred("u1", "o1", "x"), map[string]string{"accountUuid": "u1", "organizationUuid": "o1", "accessToken": "at-x", "refreshToken": "rt-x"}},
		"codex":  {codexCred("acc", "usr", "x"), map[string]string{"account_id": "acc", "access_token": "at-x", "refresh_token": "rt-x"}},
	} {
		for field, value := range c.fields {
			pair := fmt.Sprintf("%q:%q", field, value)
			if !strings.Contains(c.data, pair) {
				t.Fatalf("%s: falta %s en el ejemplo", agent, pair)
			}
			for what, repl := range map[string]string{
				"ausente": `"otro":"x"`, "vacío": fmt.Sprintf("%q:\"\"", field), "de otro tipo": fmt.Sprintf("%q:7", field),
			} {
				cases = append(cases, struct {
					name, agent, data string
					want              AgentSessionState
				}{agent + " " + field + " " + what, agent, strings.Replace(c.data, pair, repl, 1), AgentSessionInvalid})
			}
		}
	}
	// Bytes que no son UTF-8 y medios pares sustitutos: Go los cambia por U+FFFD
	// al leer el texto, pero en el archivo siguen dañados.
	for what, broken := range map[string]string{"UTF-8 inválido": "\xff", "sustituto suelto": `\ud800`} {
		for name, c := range map[string][2]string{
			"claude token":  {"claude", strings.Replace(claudeCred("u1", "o1", "x"), "rt-x", broken, 1)},
			"claude id":     {"claude", strings.Replace(claudeCred("u1", "o1", "x"), `"o1"`, `"o1`+broken+`"`, 1)},
			"codex token":   {"codex", strings.Replace(codexCred("acc", "usr", "x"), "rt-x", "rt-"+broken, 1)},
			"codex usuario": {"codex", codexWith(jwt(`{"https://api.openai.com/auth":{"user_id":"u` + broken + `"}}`))},
		} {
			cases = append(cases, struct {
				name, agent, data string
				want              AgentSessionState
			}{name + " con " + what, c[0], c[1], AgentSessionInvalid})
		}
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			state, print := inspectText(t, c.agent, c.data)
			if state != c.want || (print != "") != (c.want == AgentSessionComplete) {
				t.Errorf("sesión = %s %q, esperaba %s", state, print, c.want)
			}
		})
	}
}

func TestCredentialFingerprint(t *testing.T) {
	_, a := inspectText(t, "claude", claudeCred("u1", "o1", "x"))
	_, renewed := inspectText(t, "claude", claudeCred("u1", "o1", "y"))
	_, otherOrg := inspectText(t, "claude", claudeCred("u1", "o2", "x"))
	_, codex := inspectText(t, "codex", codexCred("u1", "o1", "x"))
	if a != renewed {
		t.Error("renovar los tokens no cambia la huella")
	}
	if a == otherOrg || a == codex {
		t.Error("otra organización u otro agente deben dar otra huella")
	}
	if len(a) != 64 || strings.Contains(a, "u1") {
		t.Errorf("huella = %q", a)
	}
}

// En Claude solo son de la cuenta sus claves; el resto queda igual, byte por
// byte. En Codex, todo el archivo.
func TestCredentialSplit(t *testing.T) {
	unknown := `{"b" : [1.50, "<é>"],  "a":12345678901234567890}`
	in := `{"pluginSecrets":` + unknown + `,` + claudeCred("u1", "o1", "x")[1:]
	o, err := parseJSONObject([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	account, rest := credentialKinds["claude"].split(o)
	if len(account) != 2 || len(rest) != 1 || string(rest[0].raw) != unknown {
		t.Errorf("claude: cuenta %v, resto %v", account, rest)
	}
	if out := string(rest.encode()); !strings.Contains(out, unknown) {
		t.Errorf("el valor cambió: %s", out)
	}
	o, _ = parseJSONObject([]byte(`{"nueva":"x",` + codexCred("acc", "usr", "x")[1:]))
	account, rest = credentialKinds["codex"].split(o)
	if len(rest) != 0 || account.text("nueva") != "x" {
		t.Errorf("codex: cuenta %v, resto %v", account, rest)
	}
}

func TestJSONObject(t *testing.T) {
	o, err := parseJSONObject([]byte(`{"a":1,"b":2,"a":3}`))
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := o.get("a"); !ok || string(v) != "3" {
		t.Errorf("clave repetida = %s", v)
	}
	if got := strings.Join(strings.Fields(string(o.set("a", []byte("9")).encode())), ""); got != `{"a":9,"b":2}` {
		t.Errorf("set = %s", got)
	}
	if got := string(jsonObject{}.encode()); got != "{}" {
		t.Errorf("vacío = %s", got)
	}
	if _, err := parseJSONObject([]byte(o.encode())); err != nil {
		t.Errorf("lo escrito no se puede leer: %v", err)
	}
}
