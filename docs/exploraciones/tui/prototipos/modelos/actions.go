package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

type sendIconsMsg struct{}

type wsStepMsg struct {
	name string
}

type targetRetryMsg struct {
	id string
}

func tickWSStep(name string) tea.Cmd {
	return tea.Tick(450*time.Millisecond, func(time.Time) tea.Msg {
		return wsStepMsg{name: name}
	})
}

func tickTargetRetry(id string) tea.Cmd {
	return tea.Tick(600*time.Millisecond, func(time.Time) tea.Msg {
		return targetRetryMsg{id: id}
	})
}

// startOpenWorkspace simula `yoby open` o el enfoque de la ventana existente.
// Si ya hay ventana abierta y no se pide una nueva, el manager enfoca esa
// ventana (donde corre el panel TUI de ese workspace).
func (a *app) startOpenWorkspace(wsIdx int, forceNew bool) tea.Cmd {
	if wsIdx < 0 || wsIdx >= len(a.store.workspaces) {
		return nil
	}
	w := &a.store.workspaces[wsIdx]
	if w.isBusy() {
		return nil
	}
	if w.state == wsUnknown {
		a.setFlash(w.target+" no responde — pulsa r para reintentar", true)
		return nil
	}
	if w.windows > 0 && !forceNew {
		w.lastUsed = "ahora"
		a.setFlash("Enfocando ventana de "+w.name+" (su panel TUI lo gestiona)", false)
		return nil
	}
	w.err = ""
	w.busyStep = 1
	if w.state == wsStopped {
		w.busy = "arrancando compose…"
		w.busyTotal = 3
	} else {
		w.busy = "abriendo ventana…"
		w.busyTotal = 2
	}
	a.setFlash("Abriendo "+w.name+"…", false)
	return tickWSStep(w.name)
}

func (a *app) advanceWSStep(name string) tea.Cmd {
	for i := range a.store.workspaces {
		w := &a.store.workspaces[i]
		if w.name != name || !w.isBusy() {
			continue
		}
		if w.busyStep < w.busyTotal {
			w.busyStep++
			if w.busyTotal == 3 && w.busyStep == 2 {
				w.busy = "aplicando capas mise…"
			} else {
				w.busy = "conectando zellij…"
			}
			return tickWSStep(name)
		}
		// Terminado
		w.busy = ""
		w.busyStep = 0
		w.busyTotal = 0
		w.state = wsRunning
		w.windows++
		w.lastUsed = "ahora"
		a.setFlash(w.name+" listo en ventana (panel activo)", false)
		return nil
	}
	return nil
}

func (a *app) retryTarget(targetID string) tea.Cmd {
	for i := range a.store.targets {
		t := &a.store.targets[i]
		if t.id == targetID {
			if t.retrying {
				return nil
			}
			t.retrying = true
			a.setFlash("Probando conexión SSH con "+t.id+"…", false)
			return tickTargetRetry(targetID)
		}
	}
	return nil
}

func (a *app) finishTargetRetry(targetID string) {
	for i := range a.store.targets {
		t := &a.store.targets[i]
		if t.id != targetID {
			continue
		}
		t.retrying = false
		if t.state == tgUnreachable {
			t.state = tgOnline
			t.errDetail = ""
			t.dockerVer = "28.3.1"
			for j := range a.store.workspaces {
				if a.store.workspaces[j].target == targetID && a.store.workspaces[j].state == wsUnknown {
					a.store.workspaces[j].state = wsStopped
					a.store.workspaces[j].reviewed = "ahora"
				}
			}
			a.setFlash(t.id+" volvió en línea · workspaces actualizados", false)
		} else {
			a.setFlash(t.id+" verificado · Docker "+t.dockerVer, false)
		}
		return
	}
}

func (a *app) upgradeWorkspaceExperience(wsIdx int) {
	if wsIdx < 0 || wsIdx >= len(a.store.workspaces) {
		return
	}
	w := &a.store.workspaces[wsIdx]
	if w.expUpgrade == "" {
		a.setFlash(w.name+" ya usa la experiencia más reciente ("+w.experience+")", false)
		return
	}
	old := w.experience
	w.experience = w.expUpgrade
	w.expUpgrade = ""
	a.setFlash(fmt.Sprintf("%s: experiencia %s → %s (se recreará al abrir)", w.name, old, w.experience), false)
}

func (a *app) upgradeTargetAgents(targetID string) {
	for i := range a.store.targets {
		t := &a.store.targets[i]
		if t.id != targetID {
			continue
		}
		if t.state == tgUnreachable {
			a.setFlash(t.id+" sin respuesta: reconecta antes de actualizar", true)
			return
		}
		updated := 0
		for j := range t.agents {
			if t.agents[j].hasUpgrade() {
				t.agents[j].version = t.agents[j].latest
				updated++
			}
		}
		if updated == 0 {
			a.setFlash("Todos los agentes en "+t.id+" ya están al día", false)
		} else {
			a.setFlash(fmt.Sprintf("%d agente(s) actualizados en %s (visible sin recrear)", updated, t.id), false)
		}
		return
	}
}

func (a *app) upgradeTargetExperience(targetID string) {
	for i := range a.store.targets {
		t := &a.store.targets[i]
		if t.id != targetID {
			continue
		}
		if t.state == tgUnreachable {
			a.setFlash(t.id+" sin respuesta: reconecta antes de actualizar", true)
			return
		}
		t.experience = t.expLatest
		n := 0
		for j := range a.store.workspaces {
			w := &a.store.workspaces[j]
			if w.target == targetID && w.expUpgrade != "" {
				w.experience = w.expUpgrade
				w.expUpgrade = ""
				n++
			}
		}
		a.setFlash(fmt.Sprintf("Experiencia %s aplicada en %s (%d workspace(s))", t.expLatest, t.id, n), false)
		return
	}
}

func (a *app) lockProjectMise(projectID string) {
	for i := range a.store.projects {
		if a.store.projects[i].id == projectID {
			a.store.projects[i].miseStatus = "al día"
			a.setFlash("yoby project lock "+projectID+" · mise.lock actualizado", false)
			return
		}
	}
}

func (a *app) handleDialogKey(k tea.KeyPressMsg) tea.Cmd {
	d := a.dlg
	if d == nil {
		return nil
	}
	key := k.String()
	switch d.kind {
	case dlgHelp:
		if key == "esc" || key == "?" || key == "q" || key == "enter" {
			a.dlg = nil
		}
		return nil

	case dlgLabels:
		total := len(a.store.labels) + 1
		switch key {
		case "esc", "f":
			a.dlg = nil
		case "down", "j":
			d.at = min(d.at+1, total-1)
		case "up", "k":
			d.at = max(d.at-1, 0)
		case "space":
			d.dirty = true
			if d.at == 0 {
				d.draftLabels = map[string]bool{}
			} else {
				lbl := a.store.labels[d.at-1]
				if d.draftLabels[lbl] {
					delete(d.draftLabels, lbl)
				} else {
					d.draftLabels[lbl] = true
				}
			}
		case "enter":
			if !d.dirty {
				d.draftLabels = map[string]bool{}
				if d.at > 0 {
					d.draftLabels[a.store.labels[d.at-1]] = true
				}
			}
			a.store.activeLabels = d.draftLabels
			a.onLabelsChanged()
			a.dlg = nil
			if len(a.store.activeLabels) == 0 {
				a.setFlash("Filtro de labels quitado (todas visibles)", false)
			} else {
				a.setFlash("Labels activas: "+strings.Join(a.store.activeLabelList(), ", "), false)
			}
		}
		return nil

	case dlgStopWS:
		switch key {
		case "esc", "n":
			a.dlg = nil
		case "enter":
			for i := range a.store.workspaces {
				if a.store.workspaces[i].name == d.targetID {
					a.store.workspaces[i].state = wsStopped
					a.store.workspaces[i].windows = 0
					break
				}
			}
			a.setFlash(d.targetID+" apagado", false)
			a.dlg = nil
		}
		return nil

	case dlgDeleteWS:
		if !d.atRisk {
			switch key {
			case "esc":
				a.dlg = nil
			case "left", "right", "h", "l", "tab":
				d.confirmYes = !d.confirmYes
			case "enter":
				if d.confirmYes {
					a.deleteWorkspaceByName(d.targetID)
				}
				a.dlg = nil
			}
			return nil
		}
		switch key {
		case "esc":
			a.dlg = nil
		case "backspace":
			if len(d.input) > 0 {
				rs := []rune(d.input)
				d.input = string(rs[:len(rs)-1])
			}
		case "enter":
			if d.input == d.targetID {
				a.deleteWorkspaceByName(d.targetID)
				a.dlg = nil
			} else {
				a.setFlash("Escribe exactamente "+d.targetID+" para confirmar", true)
			}
		default:
			if len(k.Text) > 0 {
				d.input += k.Text
			}
		}
		return nil

	case dlgDeleteEntity:
		switch key {
		case "esc":
			a.dlg = nil
		case "backspace":
			if len(d.input) > 0 {
				rs := []rune(d.input)
				d.input = string(rs[:len(rs)-1])
			}
		case "enter":
			if d.input == d.targetID {
				a.deleteEntity(d.entityKind, d.targetID)
				a.dlg = nil
			} else {
				a.setFlash("Escribe exactamente "+d.targetID+" para borrar", true)
			}
		default:
			if len(k.Text) > 0 {
				d.input += k.Text
			}
		}
		return nil

	case dlgSwitchAccount:
		switch key {
		case "esc":
			a.dlg = nil
		case "enter":
			acc, affected := a.store.switchAccount(d.accIdx)
			msg := fmt.Sprintf("Cuenta %s activa para %s (%s/%s)", acc.name, acc.agent, acc.target, acc.identity)
			if len(affected) > 0 {
				msg += " · " + strings.Join(affected, ", ")
			}
			a.setFlash(msg, false)
			a.dlg = nil
		}
		return nil

	case dlgPalette:
		items := d.filteredPalette()
		switch key {
		case "esc":
			a.dlg = nil
		case "down", "ctrl+n":
			if len(items) > 0 {
				d.at = min(d.at+1, len(items)-1)
			}
		case "up", "ctrl+p":
			d.at = max(d.at-1, 0)
		case "backspace":
			if len(d.query) > 0 {
				rs := []rune(d.query)
				d.query = string(rs[:len(rs)-1])
				d.at = 0
			}
		case "enter":
			if len(items) > 0 && d.at < len(items) {
				chosen := items[d.at]
				a.dlg = nil
				return a.runPaletteAction(chosen.id)
			}
		default:
			if len(k.Text) > 0 {
				d.query += k.Text
				d.at = 0
			}
		}
		return nil
	}
	return nil
}

func (a *app) deleteWorkspaceByName(name string) {
	a.store.workspaces = slices.DeleteFunc(a.store.workspaces, func(w workspace) bool {
		return w.name == name
	})
	a.setFlash(name+" borrado del target y del catálogo", false)
}

func (a *app) deleteEntity(kind, id string) {
	switch kind {
	case "proyecto":
		a.store.projects = slices.DeleteFunc(a.store.projects, func(p project) bool { return p.id == id })
	case "target":
		a.store.targets = slices.DeleteFunc(a.store.targets, func(t target) bool { return t.id == id })
	case "identidad":
		a.store.identities = slices.DeleteFunc(a.store.identities, func(i identity) bool { return i.id == id })
	}
	a.setFlash(fmt.Sprintf("%s %s eliminado del catálogo", kind, id), false)
}

// ---------------------------------------------------------------------------
// Bloques reutilizables de detalle (para inspectores / pestañas de A, B y C)

func renderWSReposDetail(w workspace, iw int) []string {
	lines := []string{"", section("repositorios", w.reviewed, iw), ""}
	if w.state == wsUnknown {
		lines = append(lines, "  "+sWarn.Render("? Target sin respuesta: no se pudo leer el estado de Git."))
		lines = append(lines, "  "+sMuted.Render("Pulsa r para reintentar conexión con "+w.target+"."))
		return lines
	}
	for _, r := range w.repos {
		badge := sOK.Render("✓ al día")
		if r.pending() {
			badge = sWarn.Bold(true).Render("! sin subir")
		}
		lines = append(lines, "  "+sBold.Render(fit(r.name, max(12, iw-32)))+" "+sSub.Render(fit(r.branch, 14))+" "+badge)
		if r.changes > 0 {
			lines = append(lines, "    "+sWarn.Render(fmt.Sprintf("%d archivo(s) sin commitear", r.changes)))
		}
		if r.unpushed > 0 {
			lines = append(lines, "    "+sWarn.Render(fmt.Sprintf("%d commit(s) sin subir", r.unpushed)))
		}
		if r.stashes > 0 {
			lines = append(lines, "    "+sWarn.Render(fmt.Sprintf("%d stash guardado(s)", r.stashes)))
		}
	}
	return lines
}

func renderWSExperienceDetail(w workspace, iw int) []string {
	lines := []string{
		"",
		section("experiencia del workspace", "ADR-0018", iw),
		"",
		"  " + sSub.Render(fit("imagen actual", 16)) + sBold.Render("experience-"+w.experience),
		"  " + sSub.Render(fit("target", 16)) + sText.Render(w.target),
	}
	if w.expUpgrade != "" {
		lines = append(lines,
			"  "+sSub.Render(fit("disponible", 16))+sBrand.Bold(true).Render("experience-"+w.expUpgrade+" ↑"),
			"",
			"  "+sWarn.Render("Actualizar retira el contenedor actual; el próximo"),
			"  "+sWarn.Render("yoby open crea el nuevo sin tocar tus carpetas."),
			"",
			"  "+keyCap("u", cBrand)+" "+sText.Render("actualizar experiencia a "+w.expUpgrade),
		)
	} else {
		lines = append(lines, "", "  "+sOK.Render("✓ Al día con el canal configurado."))
	}
	return lines
}

func renderWSAccountsDetail(s *store, w workspace, iw int) []string {
	lines := []string{
		"",
		section("cuentas de agentes", w.target+" · "+w.identity, iw),
		"",
	}
	found := false
	for _, idx := range s.visibleAccounts("") {
		acc := s.accounts[idx]
		if acc.target != w.target || acc.identity != w.identity {
			continue
		}
		found = true
		mark := sMuted.Render("○ ")
		st := sSub
		if acc.active {
			mark = sOK.Render("● ")
			st = sBold
		}
		lines = append(lines, "  "+mark+st.Render(fit(acc.agent, 9))+st.Render(fit(acc.name, max(10, iw-24)))+sMuted.Render(acc.lastUsed))
	}
	if !found {
		lines = append(lines, "  "+sMuted.Render("Sin cuentas guardadas para "+w.target+" / "+w.identity+"."))
	} else {
		shared := s.affectedWorkspaces(w.target, w.identity)
		lines = append(lines, "", "  "+sMuted.Render("Compartido con: "+strings.Join(shared, ", ")))
		lines = append(lines, "  "+keyCap("c", cInfo)+" "+sSub.Render("rotar cuenta activa"))
	}
	return lines
}
