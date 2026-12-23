// Prototipos comparativos del manager de yoby (Modelos A, B y C).
//
//	go run . a                         Modelo A: k9s + gh-dash (pestañas por entidad + inspector)
//	go run . b                         Modelo B: lazydocker (paneles apilados + tabs a la derecha)
//	go run . c                         Modelo C: btop/htop + paleta Space + modo Catálogo (Tab)
//	go run . dump <a|b|c> <escena> [w h]
//
// En ejecución interactiva, F1 / F2 / F3 alternan los 3 modelos en vivo
// sobre el mismo catálogo en memoria.
package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

type variant int

const (
	varA variant = iota
	varB
	varC
)

type app struct {
	variant     variant
	store       store
	w, h        int
	gfx         bool
	form        *entityForm
	dlg         *dialog
	flash       string
	flashDanger bool

	a stateA
	b stateB
	c stateC
}

func newApp(v variant) app {
	return app{
		variant: v,
		store:   sampleStore(),
		gfx:     supportsKittyGraphics(),
	}
}

func (a *app) setFlash(msg string, danger bool) {
	a.flash = msg
	a.flashDanger = danger
}

func (a *app) onLabelsChanged() {
	// Al cambiar de label se limpian búsquedas y avisos previos (privacidad).
	a.a.query, a.a.searching = "", false
	a.b.query, a.b.searching = "", false
	a.c.query, a.c.searching = "", false
	a.clampA()
	a.clampB()
	a.clampC()
}

func (a app) Init() tea.Cmd {
	if a.gfx {
		return tea.Tick(120*time.Millisecond, func(time.Time) tea.Msg { return sendIconsMsg{} })
	}
	return nil
}

func (a app) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.w, a.h = msg.Width, msg.Height
		return a, nil
	case sendIconsMsg:
		return a, tea.Raw(sendIcons())
	case wsStepMsg:
		cmd := a.advanceWSStep(msg.name)
		return a, cmd
	case targetRetryMsg:
		a.finishTargetRetry(msg.id)
		return a, nil
	case tea.KeyPressMsg:
		return a.handleKey(msg)
	}
	return a, nil
}

func (a app) handleKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := k.String()
	if key == "ctrl+c" {
		return a, tea.Sequence(tea.Raw(dropIcons()), tea.Quit)
	}

	// Formulario activo captura todo el teclado
	if a.form != nil {
		done, saved := a.form.handleKey(k, &a.store)
		if done {
			kind := a.form.kind
			title := a.form.title
			a.form = nil
			if saved {
				a.setFlash("Guardado: "+title+" (commit local)", false)
				if kind == formWorkspace && len(a.store.workspaces) > 0 {
					return a, tickWSStep(a.store.workspaces[0].name)
				}
			}
		}
		return a, nil
	}

	// Diálogo modal activo captura el teclado
	if a.dlg != nil {
		cmd := a.handleDialogKey(k)
		return a, cmd
	}

	// Teclas globales (salvo cuando se escribe en búsqueda o salto `:`)
	typing := (a.variant == varA && (a.a.searching || a.a.jumping)) ||
		(a.variant == varB && a.b.searching) ||
		(a.variant == varC && a.c.searching)

	if !typing {
		switch key {
		case "q":
			return a, tea.Sequence(tea.Raw(dropIcons()), tea.Quit)
		case "f1":
			a.variant = varA
			a.setFlash("Modelo A · k9s + gh-dash", false)
			return a, nil
		case "f2":
			a.variant = varB
			a.setFlash("Modelo B · lazydocker", false)
			return a, nil
		case "f3":
			a.variant = varC
			a.setFlash("Modelo C · btop/htop + paleta + catálogo", false)
			return a, nil
		case "?":
			a.dlg = &dialog{kind: dlgHelp}
			return a, nil
		case "f":
			a.dlg = newLabelsDialog(&a.store)
			return a, nil
		case "space":
			a.dlg = a.buildPalette()
			return a, nil
		}
	}

	var cmd tea.Cmd
	switch a.variant {
	case varA:
		cmd = a.handleKeyA(k)
	case varB:
		cmd = a.handleKeyB(k)
	case varC:
		cmd = a.handleKeyC(k)
	}
	return a, cmd
}

func (a *app) currentWSIndex() int {
	switch a.variant {
	case varA:
		return a.selectedWSIndexA()
	case varB:
		return a.selectedWSIndexB()
	default:
		return a.selectedWSIndexC()
	}
}

func (a *app) buildPalette() *dialog {
	var items []paletteItem
	if idx := a.currentWSIndex(); idx >= 0 {
		w := a.store.workspaces[idx]
		actionLabel := "Abrir ventana de " + w.name
		if w.windows > 0 {
			actionLabel = "Ir a ventana (panel TUI) de " + w.name
		}
		items = append(items,
			paletteItem{"workspace", actionLabel, "⏎", "ws:open"},
			paletteItem{"workspace", "Abrir otra ventana de " + w.name, "o", "ws:open-new"},
		)
		if w.state == wsRunning {
			items = append(items, paletteItem{"workspace", "Apagar " + w.name, "s", "ws:stop"})
		}
		if w.expUpgrade != "" {
			items = append(items, paletteItem{"experiencia", "Actualizar experiencia de " + w.name + " → " + w.expUpgrade, "u", "ws:exp"})
		}
		items = append(items, paletteItem{"workspace", "Borrar " + w.name + " (con revisión Git)", "d", "ws:delete"})
	}
	for _, accIdx := range a.store.visibleAccounts("") {
		acc := a.store.accounts[accIdx]
		if !acc.active {
			items = append(items, paletteItem{
				"agentes",
				fmt.Sprintf("Activar cuenta %s (%s en %s/%s)", acc.name, acc.agent, acc.target, acc.identity),
				"ADR-0036",
				fmt.Sprintf("acc:%d", accIdx),
			})
		}
	}
	for _, t := range a.store.visibleTargets("") {
		if t.state == tgUnreachable {
			items = append(items, paletteItem{"targets", "Reintentar conexión SSH con " + t.id, "r", "tg:retry:" + t.id})
		}
		for _, ag := range t.agents {
			if ag.hasUpgrade() {
				items = append(items, paletteItem{"agentes", "Actualizar agentes en " + t.id, "agent upgrade", "tg:agents:" + t.id})
				break
			}
		}
	}
	items = append(items,
		paletteItem{"catálogo", "Nuevo workspace", "n", "new:ws"},
		paletteItem{"catálogo", "Nuevo proyecto (sin tocar TOML)", "project create", "new:project"},
		paletteItem{"catálogo", "Nuevo target (máquina local o SSH)", "target add", "new:target"},
		paletteItem{"catálogo", "Nueva identidad (llaves SSH y Git)", "identity add", "new:identity"},
		paletteItem{"filtro", "Filtrar por labels / cliente", "f", "filter:labels"},
		paletteItem{"vista", "Cambiar a Modelo A (k9s + gh-dash)", "F1", "var:a"},
		paletteItem{"vista", "Cambiar a Modelo B (lazydocker)", "F2", "var:b"},
		paletteItem{"vista", "Cambiar a Modelo C (btop/htop + catálogo)", "F3", "var:c"},
	)
	return &dialog{kind: dlgPalette, items: items}
}

func (a *app) runPaletteAction(id string) tea.Cmd {
	switch {
	case id == "ws:open":
		return a.startOpenWorkspace(a.currentWSIndex(), false)
	case id == "ws:open-new":
		return a.startOpenWorkspace(a.currentWSIndex(), true)
	case id == "ws:stop":
		if idx := a.currentWSIndex(); idx >= 0 {
			a.dlg = newStopWSDialog(a.store.workspaces[idx])
		}
	case id == "ws:exp":
		a.upgradeWorkspaceExperience(a.currentWSIndex())
	case id == "ws:delete":
		if idx := a.currentWSIndex(); idx >= 0 {
			a.dlg = newDeleteWSDialog(a.store.workspaces[idx])
		}
	case strings.HasPrefix(id, "acc:"):
		idx, _ := strconv.Atoi(strings.TrimPrefix(id, "acc:"))
		if idx >= 0 && idx < len(a.store.accounts) {
			a.dlg = newSwitchAccountDialog(&a.store, idx)
		}
	case strings.HasPrefix(id, "tg:retry:"):
		return a.retryTarget(strings.TrimPrefix(id, "tg:retry:"))
	case strings.HasPrefix(id, "tg:agents:"):
		a.upgradeTargetAgents(strings.TrimPrefix(id, "tg:agents:"))
	case id == "new:ws":
		a.form = newWorkspaceForm(&a.store, "", "")
	case id == "new:project":
		a.form = newProjectForm(&a.store, "")
	case id == "new:target":
		a.form = newTargetForm(&a.store, "")
	case id == "new:identity":
		a.form = newIdentityForm(&a.store, "")
	case id == "filter:labels":
		a.dlg = newLabelsDialog(&a.store)
	case id == "var:a":
		a.variant = varA
	case id == "var:b":
		a.variant = varB
	case id == "var:c":
		a.variant = varC
	}
	return nil
}

func (a app) View() tea.View {
	v := tea.NewView(a.render())
	v.AltScreen = true
	v.WindowTitle = "yoby · manager"
	return v
}

func (a app) render() string {
	if a.w == 0 || a.h == 0 {
		return ""
	}
	var base string
	switch a.variant {
	case varA:
		base = a.viewA()
	case varB:
		base = a.viewB()
	case varC:
		base = a.viewC()
	}

	if a.form != nil {
		fw := min(max(56, a.w-16), min(82, a.w-2))
		fh := min(max(18, a.h-4), a.h-2)
		return overlayCenter(base, a.form.renderBox(fw, fh, a.gfx), a.w, a.h)
	}
	if a.dlg != nil {
		return overlayCenter(base, a.dlg.renderModal(&a.store, a.w, a.h), a.w, a.h)
	}
	return base
}

func parseVariant(s string) (variant, bool) {
	switch strings.ToLower(s) {
	case "a", "k9s":
		return varA, true
	case "b", "lazydocker":
		return varB, true
	case "c", "btop", "htop":
		return varC, true
	}
	return varA, false
}

func main() {
	args := os.Args[1:]
	if len(args) >= 3 && args[0] == "dump" {
		v, ok := parseVariant(args[1])
		if !ok {
			fmt.Fprintln(os.Stderr, "uso: dump <a|b|c> <escena> [w h]")
			os.Exit(2)
		}
		a := newApp(v)
		a.w, a.h, a.gfx = 120, 32, true
		if len(args) >= 5 {
			a.w, _ = strconv.Atoi(args[3])
			a.h, _ = strconv.Atoi(args[4])
		}
		applyScene(&a, args[2])
		fmt.Print(a.render())
		return
	}

	v := varA
	if len(args) > 0 {
		if parsed, ok := parseVariant(args[0]); ok {
			v = parsed
		}
	}
	a := newApp(v)
	a.setFlash("F1 Modelo A · F2 Modelo B · F3 Modelo C · ? ayuda", false)
	if _, err := tea.NewProgram(a).Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func applyScene(a *app, scene string) {
	switch scene {
	case "default":
		a.a.cursor[tabAWorkspaces] = 1
		a.b.wsCur = 1
		a.c.wsCur = 1
	case "inspector":
		a.a.cursor[tabAWorkspaces] = 1
		a.a.inspector = true
		a.a.inspTab = 0
	case "agentes":
		a.a.tab = tabAAgents
		a.a.inspector = true
		a.a.cursor[tabAAgents] = 1
		a.b.focus = paneBTargets
		a.b.targetCur = 2
		a.b.rightTab[paneBTargets] = 1
		a.c.catalogMode = true
		a.c.catSec = catAgents
	case "catalogo":
		a.a.tab = tabAProjects
		a.a.inspector = true
		a.a.cursor[tabAProjects] = 1
		a.b.focus = paneBProjects
		a.b.projCur = 2
		a.c.catalogMode = true
		a.c.catSec = catProjects
		a.c.catCur[catProjects] = 1
	case "paleta":
		a.c.wsCur = 1
		a.dlg = a.buildPalette()
	case "editar-proyecto":
		a.form = newProjectForm(&a.store, "pagos")
	case "borrar":
		a.a.cursor[tabAWorkspaces] = 1
		a.b.wsCur = 1
		a.c.wsCur = 1
		a.dlg = newDeleteWSDialog(a.store.workspaces[1])
		a.dlg.input = "api-pa"
	case "label-acme":
		a.store.activeLabels = map[string]bool{"acme": true}
		a.onLabelsChanged()
	case "agrupado":
		a.c.group = groupByProject
		a.c.wsCur = 1
	}
}
