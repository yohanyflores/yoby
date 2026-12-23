package local

import (
	"errors"
	"os"
	"slices"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/yohanyflores/yoby/internal/plan"
)

// Cuentas guardadas de los agentes (ADR-0036): se observan y se cambian con
// recorridos anclados desde la raíz, porque la credencial en uso está en una
// carpeta que escribe el contenedor. El que llama tiene el candado de las
// cuentas de la raíz.

const (
	accountsDirName = "agent-accounts"
	accountFileExt  = ".json"
	// accountTempName es el único temporal, en user/agent-accounts/, que ningún
	// contenedor monta. Con un nombre fijo, el que dejó un corte lo reemplaza
	// la escritura siguiente.
	accountTempName = ".pending.tmp"

	maxCredentialSize  = 1 << 20
	maxClaudeStateSize = 32 << 20
)

// Errores de los pasos: mensajes fijos, porque la causa podría citar lo que
// escribió el contenedor.
var (
	errAccountName       = errors.New("nombre de perfil, agente o cuenta inválido")
	errAccountSession    = errors.New("la sesión en uso cambió mientras se ejecutaba el comando")
	errAccountStored     = errors.New("lo guardado de la cuenta falta, cambió o está dañado")
	errAccountExists     = errors.New("ya hay una cuenta guardada con ese nombre")
	errAccountFolder     = errors.New("no se pudo abrir la carpeta de la sesión o la de las cuentas (¿un enlace simbólico?)")
	errAccountSize       = errors.New("el archivo resultante supera el tamaño máximo")
	errAccountDevice     = errors.New("user/agent-accounts/ y user/identities/ están en sistemas de archivos distintos")
	errAccountWrite      = errors.New("no se pudo escribir el archivo (¿permisos o espacio en disco?)")
	errAccountLabelFile  = errors.New("no se pudo leer " + claudeStateFile)
	errAccountNoLabel    = errors.New("la cuenta no tiene guardado el nombre que muestra Claude")
	errAccountNoLabelFor = errors.New("el agente no guarda aparte el nombre de la cuenta")
)

// accountRenameHook, si no es nil, corre antes de publicar cada archivo
// (pruebas de cortes).
var accountRenameHook func(name string) error

// AgentSession es la sesión en uso de un agente.
type AgentSession struct {
	State AgentSessionState
	// Print es la huella de su identidad, si está completa.
	Print string
}

// StoredAgentAccount es una cuenta guardada. Dañada no tiene huella.
type StoredAgentAccount struct {
	Name    string
	Print   string
	Damaged bool
}

// AgentAccounts es lo observado de las cuentas de un agente en un perfil.
type AgentAccounts struct {
	Session  AgentSession
	Accounts []StoredAgentAccount
}

// ObserveAgentAccounts lee la sesión en uso y las cuentas guardadas de un
// agente, sin modificar nada. Lo que no existe cuenta como vacío.
func ObserveAgentAccounts(root, identity, agent string) (AgentAccounts, error) {
	ref := plan.AgentAccountRef{Root: root, Identity: identity, Agent: agent}
	kind, err := accountKind(ref)
	if err != nil {
		return AgentAccounts{}, err
	}
	var out AgentAccounts
	out.Session, _ = readSession(ref, kind)

	dirfd, err := openAccountDir(accountsDirParts(ref), root, false)
	if errors.Is(err, syscall.ENOENT) {
		return out, nil
	}
	if err != nil {
		return AgentAccounts{}, errAccountFolder
	}
	defer syscall.Close(dirfd)
	names, err := listAnchored(dirfd)
	if err != nil {
		return AgentAccounts{}, errAccountFolder
	}
	for _, file := range names {
		name, ok := strings.CutSuffix(file, accountFileExt)
		if !ok || !validAccountPart(name) {
			continue
		}
		stored := StoredAgentAccount{Name: name, Damaged: true}
		if a, state := readStored(dirfd, name, kind); state == storedComplete {
			stored.Damaged, stored.Print = false, fingerprint(agent, a.identity)
		}
		out.Accounts = append(out.Accounts, stored)
	}
	return out, nil
}

func validAccountPart(s string) bool {
	return s != "" && !strings.HasPrefix(s, ".") && !strings.ContainsAny(s, "/\x00")
}

// accountKind valida los nombres de ref, menos la cuenta, y devuelve cómo es la
// credencial de su agente.
func accountKind(ref plan.AgentAccountRef) (credentialKind, error) {
	kind, ok := credentialKinds[ref.Agent]
	if !ok || !validAccountPart(ref.Identity) {
		return credentialKind{}, errAccountName
	}
	return kind, nil
}

func accountsDirParts(ref plan.AgentAccountRef) []string {
	return []string{"user", accountsDirName, ref.Identity, ref.Agent}
}

func sessionDirParts(ref plan.AgentAccountRef) []string {
	return []string{"user", "identities", ref.Identity, ref.Agent}
}

func openAccountDir(parts []string, root string, create bool) (int, error) {
	return anchoredDir(root, parts, create, 0o700)
}

// listAnchored devuelve, en orden, los nombres de la carpeta dirfd (O_PATH).
func listAnchored(dirfd int) ([]string, error) {
	fd, err := syscall.Openat(dirfd, ".", syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	dir := os.NewFile(uintptr(fd), accountsDirName)
	defer dir.Close()
	names, err := dir.Readdirnames(-1)
	slices.Sort(names)
	return names, err
}

// readSession lee la credencial en uso. El objeto es el archivo entero, y está
// vacío si no se puede usar.
func readSession(ref plan.AgentAccountRef, kind credentialKind) (AgentSession, jsonObject) {
	invalid := AgentSession{State: AgentSessionInvalid}
	dirfd, err := openAccountDir(sessionDirParts(ref), ref.Root, false)
	if errors.Is(err, syscall.ENOENT) {
		return AgentSession{State: AgentSessionNone}, nil
	}
	if err != nil {
		return invalid, nil
	}
	defer syscall.Close(dirfd)
	entry, err := statAnchoredMax(dirfd, kind.file, maxCredentialSize)
	switch {
	case err != nil:
		return invalid, nil
	case !entry.exists:
		return AgentSession{State: AgentSessionNone}, nil
	case !entry.regular:
		return invalid, nil
	}
	o, err := parseJSONObject(entry.data)
	if err != nil {
		return invalid, nil
	}
	state, id := kind.inspect(o)
	s := AgentSession{State: state}
	if state == AgentSessionComplete {
		s.Print = fingerprint(ref.Agent, id)
	}
	return s, o
}

type storedState int

const (
	storedMissing storedState = iota
	storedDamaged
	storedComplete
)

func readStored(dirfd int, name string, kind credentialKind) (storedAccount, storedState) {
	entry, err := statAnchoredMax(dirfd, name+accountFileExt, maxCredentialSize)
	switch {
	case err != nil:
		return storedAccount{}, storedDamaged
	case !entry.exists:
		return storedAccount{}, storedMissing
	case !entry.regular:
		return storedAccount{}, storedDamaged
	}
	a, ok := kind.parseStoredAccount(entry.data)
	if !ok {
		return storedAccount{}, storedDamaged
	}
	return a, storedComplete
}

// openStored abre la carpeta de las cuentas y lee la de ref, que debe estar
// completa y tener la huella print. El que llama cierra el descriptor.
func openStored(ref plan.AgentAccountRef, kind credentialKind, print string) (int, storedAccount, error) {
	if !validAccountPart(ref.Account) {
		return -1, storedAccount{}, errAccountName
	}
	dirfd, err := openAccountDir(accountsDirParts(ref), ref.Root, false)
	if errors.Is(err, syscall.ENOENT) {
		return -1, storedAccount{}, errAccountStored
	}
	if err != nil {
		return -1, storedAccount{}, errAccountFolder
	}
	a, state := readStored(dirfd, ref.Account, kind)
	if state != storedComplete || fingerprint(ref.Agent, a.identity) != print {
		syscall.Close(dirfd)
		return -1, storedAccount{}, errAccountStored
	}
	return dirfd, a, nil
}

// publishAccountFile escribe data completo en el temporal de
// user/agent-accounts/ y lo renombra a name en dirfd. Con exclusive no
// reemplaza lo que haya. Un resultado que supera max, que después no se podría
// leer, no se publica.
func publishAccountFile(root string, dirfd int, name string, data []byte, perm uint32, max int, exclusive bool) error {
	if len(data) > max {
		return errAccountSize
	}
	tmpDir, err := openAccountDir([]string{"user", accountsDirName}, root, true)
	if err != nil {
		return errAccountFolder
	}
	defer syscall.Close(tmpDir)
	if err := syscall.Unlinkat(tmpDir, accountTempName); err != nil && !errors.Is(err, syscall.ENOENT) {
		return errAccountWrite
	}
	fd, err := syscall.Openat(tmpDir, accountTempName, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return errAccountWrite
	}
	f := os.NewFile(uintptr(fd), accountTempName)
	defer f.Close()
	fail := func(err error) error {
		_ = syscall.Unlinkat(tmpDir, accountTempName)
		return err
	}
	if err := syscall.Fchmod(fd, perm); err != nil {
		return fail(errAccountWrite)
	}
	if _, err := f.Write(data); err != nil {
		return fail(errAccountWrite)
	}
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		return fail(errAccountWrite)
	}
	if accountRenameHook != nil {
		if err := accountRenameHook(name); err != nil {
			return fail(err)
		}
	}
	var flags uint
	if exclusive {
		flags = unix.RENAME_NOREPLACE
	}
	switch err := unix.Renameat2(tmpDir, accountTempName, dirfd, name, flags); {
	case errors.Is(err, unix.EEXIST):
		return fail(errAccountExists)
	case errors.Is(err, unix.EXDEV):
		return fail(errAccountDevice)
	case err != nil:
		return fail(errAccountWrite)
	}
	return nil
}

func runAgentAccountSaveStep(s plan.AgentAccountSaveStep) error {
	kind, err := accountKind(s.AgentAccountRef)
	if err != nil {
		return err
	}
	if !validAccountPart(s.Account) {
		return errAccountName
	}
	session, o := readSession(s.AgentAccountRef, kind)
	if session.State != AgentSessionComplete || session.Print != s.Session {
		return errAccountSession
	}
	dirfd, err := openAccountDir(accountsDirParts(s.AgentAccountRef), s.Root, true)
	if err != nil {
		return errAccountFolder
	}
	defer syscall.Close(dirfd)
	prev, state := readStored(dirfd, s.Account, kind)
	if state == storedDamaged || state == storedComplete && fingerprint(s.Agent, prev.identity) != s.Session {
		return errAccountStored
	}
	_, id := kind.inspect(o)
	account := storedAccount{identity: id, label: prev.label}
	account.credential, _ = kind.split(o)
	if s.Agent == claudeAgent {
		// Un Claude abierto con otra cuenta deja ahí la suya: esa no se guarda.
		if _, entry, err := readClaudeState(s.AgentAccountRef); err == nil {
			if label, ok := entry.object.get(claudeLabelKey); ok && labelMatches(label, id) {
				account.label = label
			}
		}
	}
	return publishAccountFile(s.Root, dirfd, s.Account+accountFileExt, account.encode(), 0o600, maxCredentialSize, state == storedMissing)
}

func runAgentAccountRenameStep(s plan.AgentAccountRenameStep) error {
	kind, err := accountKind(s.AgentAccountRef)
	if err != nil {
		return err
	}
	if !validAccountPart(s.NewAccount) {
		return errAccountName
	}
	dirfd, _, err := openStored(s.AgentAccountRef, kind, s.Print)
	if err != nil {
		return err
	}
	defer syscall.Close(dirfd)
	if accountRenameHook != nil {
		if err := accountRenameHook(s.NewAccount + accountFileExt); err != nil {
			return err
		}
	}
	err = unix.Renameat2(dirfd, s.Account+accountFileExt, dirfd, s.NewAccount+accountFileExt, unix.RENAME_NOREPLACE)
	if errors.Is(err, unix.EEXIST) {
		return errAccountExists
	}
	if err != nil {
		return errAccountWrite
	}
	return nil
}

func runAgentAccountActivateStep(s plan.AgentAccountActivateStep) error {
	kind, err := accountKind(s.AgentAccountRef)
	if err != nil {
		return err
	}
	stored, account, err := openStored(s.AgentAccountRef, kind, s.Print)
	if err != nil {
		return err
	}
	syscall.Close(stored)
	session, o := readSession(s.AgentAccountRef, kind)
	want := AgentSession{State: AgentSessionNone}
	if s.Session != "" {
		want = AgentSession{State: AgentSessionComplete, Print: s.Session}
	}
	if session != want {
		return errAccountSession
	}
	_, rest := kind.split(o)
	dirfd, err := openAccountDir(sessionDirParts(s.AgentAccountRef), s.Root, true)
	if err != nil {
		return errAccountFolder
	}
	defer syscall.Close(dirfd)
	return publishAccountFile(s.Root, dirfd, kind.file, append(slices.Clone(rest), account.credential...).encode(), 0o600, maxCredentialSize, false)
}

func runAgentAccountSignOutStep(s plan.AgentAccountSignOutStep) error {
	kind, err := accountKind(s.AgentAccountRef)
	if err != nil {
		return err
	}
	stored, _, err := openStored(s.AgentAccountRef, kind, s.Session)
	if err != nil {
		return err
	}
	syscall.Close(stored)
	session, o := readSession(s.AgentAccountRef, kind)
	if session.State != AgentSessionComplete || session.Print != s.Session {
		return errAccountSession
	}
	dirfd, err := openAccountDir(sessionDirParts(s.AgentAccountRef), s.Root, false)
	if err != nil {
		return errAccountFolder
	}
	defer syscall.Close(dirfd)
	if _, rest := kind.split(o); len(rest) > 0 {
		return publishAccountFile(s.Root, dirfd, kind.file, rest.encode(), 0o600, maxCredentialSize, false)
	}
	// Sin nada más que conservar, como al cerrar la sesión en el agente.
	if err := syscall.Unlinkat(dirfd, kind.file); err != nil {
		return errAccountWrite
	}
	return nil
}

// claudeState es .claude.json: sus claves y su permiso.
type claudeState struct {
	object jsonObject
	perm   uint32
}

// readClaudeState lee .claude.json; exists es false si no hay.
func readClaudeState(ref plan.AgentAccountRef) (exists bool, _ claudeState, _ error) {
	dirfd, err := openAccountDir(sessionDirParts(ref), ref.Root, false)
	if err != nil {
		return false, claudeState{}, errAccountFolder
	}
	defer syscall.Close(dirfd)
	entry, err := statAnchoredMax(dirfd, claudeStateFile, maxClaudeStateSize)
	if err != nil || entry.exists && !entry.regular {
		return false, claudeState{}, errAccountLabelFile
	}
	if !entry.exists {
		return false, claudeState{}, nil
	}
	o, err := parseJSONObject(entry.data)
	if err != nil {
		return false, claudeState{}, errAccountLabelFile
	}
	return true, claudeState{object: o, perm: uint32(entry.perm)}, nil
}

func runAgentAccountLabelStep(s plan.AgentAccountLabelStep) error {
	kind, err := accountKind(s.AgentAccountRef)
	if err != nil {
		return err
	}
	if s.Agent != claudeAgent {
		return errAccountNoLabelFor
	}
	stored, account, err := openStored(s.AgentAccountRef, kind, s.Print)
	if err != nil {
		return err
	}
	syscall.Close(stored)
	if session, _ := readSession(s.AgentAccountRef, kind); session.Print != s.Print {
		return errAccountSession
	}
	exists, state, err := readClaudeState(s.AgentAccountRef)
	if err != nil || !exists {
		return err
	}
	if label, ok := state.object.get(claudeLabelKey); ok && labelMatches(label, account.identity) {
		return nil
	}
	if account.label == nil {
		return errAccountNoLabel
	}
	dirfd, err := openAccountDir(sessionDirParts(s.AgentAccountRef), s.Root, false)
	if err != nil {
		return errAccountFolder
	}
	defer syscall.Close(dirfd)
	return publishAccountFile(s.Root, dirfd, claudeStateFile, state.object.set(claudeLabelKey, account.label).encode(), state.perm, maxClaudeStateSize, false)
}
