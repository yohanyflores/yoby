package main

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// Modelo B: estilo lazydocker.
// Columna izquierda con 4 paneles en acordeón (el panel enfocado se expande):
// 1 workspaces · 2 proyectos · 3 targets · 4 identidades.
// Columna derecha multi-pestaña ([ / ]) sin espacio muerto y con acciones directas.

type paneB int

const (
	paneBWorkspaces paneB = iota
	paneBProjects
	paneBTargets
	paneBIdentities
)

type stateB struct {
	focus        paneB
	wsCur        int
	projCur      int // 0 = todos, 1..n = proyectos visibles
	targetCur    int // 0 = todos, 1..n = targets visibles
	identCur     int
	projFilter   string
	targetFilter string
	rightTab     [4]int
	searching    bool
	query        string
}

func (a *app) clampB() {
	s := &a.store
	st := &a.b

	projs := s.visibleProjects("")
	if st.projFilter != "" {
		idx := slices.IndexFunc(projs, func(p project) bool { return p.id == st.projFilter })
		if idx < 0 {
			st.projFilter, st.projCur = "", 0
		} else {
			st.projCur = idx + 1
		}
	} else {
		st.projCur = max(0, min(st.projCur, len(projs)))
	}

	tgs := s.visibleTargets("")
	if st.targetFilter != "" {
		idx := slices.IndexFunc(tgs, func(t target) bool { return t.id == st.targetFilter })
		if idx < 0 {
			st.targetFilter, st.targetCur = "", 0
		} else {
			st.targetCur = idx + 1
		}
	} else {
		st.targetCur = max(0, min(st.targetCur, len(tgs)))
	}

	wss := s.visibleWorkspaces(st.projFilter, st.targetFilter, st.query)
	if len(wss) == 0 {
		st.wsCur = 0
	} else {
		st.wsCur = max(0, min(st.wsCur, len(wss)-1))
	}

	idns := s.visibleIdentities("")
	if len(idns) == 0 {
		st.identCur = 0
	} else {
		st.identCur = max(0, min(st.identCur, len(idns)-1))
	}
}

func (a *app) selectedWSIndexB() int {
	vis := a.store.visibleWorkspaces(a.b.projFilter, a.b.targetFilter, a.b.query)
	if len(vis) == 0 || a.b.wsCur >= len(vis) {
		return -1
	}
	return vis[a.b.wsCur]
}

func (a *app) selectedProjectB() (project, bool) {
	projs := a.store.visibleProjects("")
	if a.b.projCur == 0 || a.b.projCur-1 >= len(projs) {
		return project{}, false
	}
	return projs[a.b.projCur-1], true
}

func (a *app) selectedTargetB() (target, bool) {
	tgs := a.store.visibleTargets("")
	if a.b.targetCur == 0 || a.b.targetCur-1 >= len(tgs) {
		return target{}, false
	}
	return tgs[a.b.targetCur-1], true
}

func (a *app) selectedIdentityB() (identity, bool) {
	idns := a.store.visibleIdentities("")
	if len(idns) == 0 || a.b.identCur >= len(idns) {
		return identity{}, false
	}
	return idns[a.b.identCur], true
}

func (a *app) maxRightTabB(p paneB) int {
	switch p {
	case paneBWorkspaces:
		return 3 // Resumen, Repos, Cuentas, Experiencia
	case paneBProjects:
		return 2 // Resumen, Repos y Mise, Workspaces
	case paneBTargets:
		return 2 // Salud, Agentes, Experiencia
	default:
		return 1 // Llaves y Git, Uso
	}
}

func (a *app) handleKeyB(k tea.KeyPressMsg) tea.Cmd {
	st := &a.b
	key := k.String()

	if st.searching {
		switch key {
		case "esc":
			st.searching, st.query = false, ""
		case "enter":
			st.searching = false
		case "backspace":
			if len(st.query) > 0 {
				rs := []rune(st.query)
				st.query = string(rs[:len(rs)-1])
				st.wsCur = 0
			}
		case "down":
			st.wsCur++
		case "up":
			st.wsCur--
		default:
			if len(k.Text) > 0 {
				st.query += k.Text
				st.wsCur = 0
			}
		}
		a.clampB()
		return nil
	}

	switch key {
	case "1":
		st.focus = paneBWorkspaces
	case "2":
		st.focus = paneBProjects
	case "3":
		st.focus = paneBTargets
	case "4":
		st.focus = paneBIdentities
	case "tab":
		st.focus = (st.focus + 1) % 4
	case "shift+tab":
		st.focus = (st.focus + 3) % 4
	case "[", "h", "left":
		st.rightTab[st.focus] = max(0, st.rightTab[st.focus]-1)
	case "]", "l", "right":
		st.rightTab[st.focus] = min(a.maxRightTabB(st.focus), st.rightTab[st.focus]+1)
	case "/":
		st.focus, st.searching = paneBWorkspaces, true
	case "esc":
		if st.query != "" {
			st.query = ""
		} else if st.projFilter != "" || st.targetFilter != "" {
			st.projFilter, st.targetFilter = "", ""
			st.projCur, st.targetCur = 0, 0
		} else if st.focus != paneBWorkspaces {
			st.focus = paneBWorkspaces
		}
	case "j", "down":
		switch st.focus {
		case paneBWorkspaces:
			st.wsCur++
		case paneBProjects:
			st.projCur++
			a.syncProjectFilterB()
		case paneBTargets:
			st.targetCur++
			a.syncTargetFilterB()
		case paneBIdentities:
			st.identCur++
		}
	case "k", "up":
		switch st.focus {
		case paneBWorkspaces:
			st.wsCur--
		case paneBProjects:
			st.projCur--
			a.syncProjectFilterB()
		case paneBTargets:
			st.targetCur--
			a.syncTargetFilterB()
		case paneBIdentities:
			st.identCur--
		}
	case "enter":
		switch st.focus {
		case paneBWorkspaces:
			if idx := a.selectedWSIndexB(); idx >= 0 {
				return a.startOpenWorkspace(idx, false)
			}
		case paneBProjects:
			if p, ok := a.selectedProjectB(); ok && a.store.projectWSCount(p.id) == 0 {
				a.form = newWorkspaceForm(&a.store, p.id, "")
			} else {
				st.focus = paneBWorkspaces
			}
		case paneBTargets:
			st.focus = paneBWorkspaces
		case paneBIdentities:
			if idn, ok := a.selectedIdentityB(); ok {
				a.form = newIdentityForm(&a.store, idn.id)
			}
		}
	case "n":
		switch st.focus {
		case paneBWorkspaces:
			a.form = newWorkspaceForm(&a.store, st.projFilter, st.targetFilter)
		case paneBProjects:
			a.form = newProjectForm(&a.store, "")
		case paneBTargets:
			a.form = newTargetForm(&a.store, "")
		case paneBIdentities:
			a.form = newIdentityForm(&a.store, "")
		}
	case "e":
		switch st.focus {
		case paneBProjects:
			if p, ok := a.selectedProjectB(); ok {
				a.form = newProjectForm(&a.store, p.id)
			}
		case paneBTargets:
			if t, ok := a.selectedTargetB(); ok {
				a.form = newTargetForm(&a.store, t.id)
			}
		case paneBIdentities:
			if idn, ok := a.selectedIdentityB(); ok {
				a.form = newIdentityForm(&a.store, idn.id)
			}
		}
	case "o":
		if st.focus == paneBWorkspaces {
			if idx := a.selectedWSIndexB(); idx >= 0 {
				return a.startOpenWorkspace(idx, true)
			}
		}
	case "s":
		if st.focus == paneBWorkspaces {
			if idx := a.selectedWSIndexB(); idx >= 0 {
				w := a.store.workspaces[idx]
				if w.state == wsRunning && !w.isBusy() {
					a.dlg = newStopWSDialog(w)
				}
			}
		}
	case "d":
		switch st.focus {
		case paneBWorkspaces:
			if idx := a.selectedWSIndexB(); idx >= 0 {
				a.dlg = newDeleteWSDialog(a.store.workspaces[idx])
			}
		case paneBProjects:
			if p, ok := a.selectedProjectB(); ok {
				if n := a.store.projectWSCount(p.id); n > 0 {
					a.setFlash(fmt.Sprintf("%s tiene %d workspace(s); bórralos primero", p.id, n), true)
				} else {
					a.dlg = newDeleteEntityDialog("proyecto", p.id)
				}
			}
		case paneBTargets:
			if t, ok := a.selectedTargetB(); ok {
				if n := a.store.targetAllWSCount(t.id); n > 0 {
					a.setFlash(fmt.Sprintf("%s tiene %d workspace(s) registrados", t.id, n), true)
				} else {
					a.dlg = newDeleteEntityDialog("target", t.id)
				}
			}
		case paneBIdentities:
			if idn, ok := a.selectedIdentityB(); ok {
				if n := a.store.identityAllProjectsCount(idn.id); n > 0 {
					a.setFlash(fmt.Sprintf("%s está en uso por %d proyecto(s)", idn.id, n), true)
				} else {
					a.dlg = newDeleteEntityDialog("identidad", idn.id)
				}
			}
		}
	case "r":
		switch st.focus {
		case paneBWorkspaces:
			if idx := a.selectedWSIndexB(); idx >= 0 {
				w := &a.store.workspaces[idx]
				if w.state == wsUnknown {
					return a.retryTarget(w.target)
				}
				w.reviewed = "ahora"
				a.setFlash("Repositorios de "+w.name+" revisados", false)
			}
		case paneBTargets:
			if t, ok := a.selectedTargetB(); ok {
				return a.retryTarget(t.id)
			}
		}
	case "c":
		if st.focus == paneBWorkspaces {
			if idx := a.selectedWSIndexB(); idx >= 0 {
				w := a.store.workspaces[idx]
				for _, accIdx := range a.store.visibleAccounts("") {
					acc := a.store.accounts[accIdx]
					if acc.target == w.target && acc.identity == w.identity && !acc.active {
						a.dlg = newSwitchAccountDialog(&a.store, accIdx)
						return nil
					}
				}
				a.setFlash("Sin otra cuenta guardada para "+w.target+"/"+w.identity, false)
			}
		}
	case "u":
		switch st.focus {
		case paneBWorkspaces:
			if idx := a.selectedWSIndexB(); idx >= 0 {
				a.upgradeWorkspaceExperience(idx)
			}
		case paneBTargets:
			if t, ok := a.selectedTargetB(); ok {
				if st.rightTab[paneBTargets] == 1 {
					a.upgradeTargetAgents(t.id)
				} else {
					a.upgradeTargetExperience(t.id)
				}
			}
		}
	case "L":
		if st.focus == paneBProjects {
			if p, ok := a.selectedProjectB(); ok {
				a.lockProjectMise(p.id)
			}
		}
	}
	a.clampB()
	return nil
}

func (a *app) syncProjectFilterB() {
	projs := a.store.visibleProjects("")
	a.b.projCur = max(0, min(a.b.projCur, len(projs)))
	if a.b.projCur == 0 {
		a.b.projFilter = ""
	} else {
		a.b.projFilter = projs[a.b.projCur-1].id
	}
	a.b.wsCur = 0
}

func (a *app) syncTargetFilterB() {
	tgs := a.store.visibleTargets("")
	a.b.targetCur = max(0, min(a.b.targetCur, len(tgs)))
	if a.b.targetCur == 0 {
		a.b.targetFilter = ""
	} else {
		a.b.targetFilter = tgs[a.b.targetCur-1].id
	}
	a.b.wsCur = 0
}

func (a *app) viewB() string {
	a.clampB()
	st := &a.b

	// Barra superior
	left := []seg{P(pill("yoby", cBrand))}
	if a.store.hasLabelFilter() {
		left = append(left, S("  f ", sMuted), P(chip("#"+strings.Join(a.store.activeLabelList(), ","), cOK)))
	} else {
		left = append(left, S("  f ", sBrand), S("todas las labels", sSub))
	}
	if st.projFilter != "" {
		left = append(left, S("  · ", sMuted), P(chip("proyecto: "+st.projFilter, cBrand)))
	}
	if st.targetFilter != "" {
		left = append(left, S("  · ", sMuted), P(chip("target: "+st.targetFilter, cInfo)))
	}
	var right []seg
	if down := a.store.unreachableVisibleTargets(); len(down) > 0 {
		right = append(right, S(" ✗ "+down[0].id+" sin respuesta ", sDanger))
	}
	right = append(right, S(" ", sMuted), P(chip("B · lazydocker", cMauve)))
	topBar := bar(a.w, left, right)

	bodyH := a.h - 2
	lw := max(36, a.w*43/100)
	rw := a.w - lw

	// Alturas en acordeón: el panel enfocado se expande; los demás quedan compactos (3 líneas).
	hWS, hProj, hTarget, hIdent := 3, 3, 3, 3
	avail := max(4, bodyH-9)
	switch st.focus {
	case paneBWorkspaces:
		if bodyH >= 26 {
			hProj, hTarget, hIdent = 5, 5, 3
			hWS = bodyH - hProj - hTarget - hIdent
		} else {
			hWS = avail
		}
	case paneBProjects:
		hProj = avail
	case paneBTargets:
		hTarget = avail
	case paneBIdentities:
		hIdent = avail
	}

	leftCol := lipgloss.JoinVertical(lipgloss.Left,
		a.boxWorkspacesB(lw, hWS),
		a.boxProjectsB(lw, hProj),
		a.boxTargetsB(lw, hTarget),
		a.boxIdentitiesB(lw, hIdent),
	)
	rightCol := a.rightPaneB(rw, bodyH)

	return topBar + "\n" + lipgloss.JoinHorizontal(lipgloss.Top, leftCol, rightCol) + "\n" + a.bottomBarB()
}

func (a *app) boxWorkspacesB(w, h int) string {
	st := &a.b
	focused := st.focus == paneBWorkspaces && a.form == nil && a.dlg == nil
	vis := a.store.visibleWorkspaces(st.projFilter, st.targetFilter, st.query)
	title := "¹ workspaces"
	if st.searching {
		title += " / " + tail(st.query, max(6, w-20)) + "█"
	} else if st.query != "" {
		title += " / " + tail(st.query, max(6, w-19))
	}
	iw := w - 2
	var rows []string
	for i, idx := range vis {
		ws := a.store.workspaces[idx]
		p, _ := a.store.projectByID(ws.project)
		sel := i == st.wsCur
		dot := wsStateDot(ws)
		win := S("   ", sMuted)
		if ws.windows > 0 {
			win = S("▣  ", sInfo)
		}
		pend := S("  ", sMuted)
		if ws.hasPending() {
			pend = S("! ", sWarn.Bold(true))
		}
		nameW := max(10, iw-25)
		rows = append(rows, rowLine(iw, sel, focused, projectColor(p.icon),
			dot, S(" ", sText),
			S(fit(ws.name, nameW), sBold),
			pend, win,
			S(fit(ws.target, 9), targetNameStyle(a.store, ws.target)),
			S(fit(ws.lastUsed, 5), sMuted),
		))
	}
	if len(rows) == 0 {
		rows = []string{"  " + sMuted.Render("Sin workspaces en este filtro.")}
	}
	bc := cBorder
	if focused {
		bc = cBrand
	}
	tag := fmt.Sprintf("%d/%d", min(st.wsCur+1, len(vis)), len(vis))
	return box(title, tag, scrollWindow(rows, st.wsCur, h-2), w, h, bc, cText)
}

func (a *app) boxProjectsB(w, h int) string {
	st := &a.b
	focused := st.focus == paneBProjects && a.form == nil && a.dlg == nil
	projs := a.store.visibleProjects("")
	iw := w - 2
	var rows []string
	rows = append(rows, rowLine(iw, st.projCur == 0, focused, cBrand, S("* ", sBrand), S("todos los proyectos", sText)))
	for i, p := range projs {
		n := a.store.projectWSCount(p.id)
		nStr, nSt := fmt.Sprintf("%d ws", n), sSub
		if n == 0 {
			nStr, nSt = "sin ws", sMuted
		}
		rows = append(rows, rowLine(iw, st.projCur == i+1, focused, projectColor(p.icon),
			S("■ ", fg(projectColor(p.icon))),
			S(fit(p.id, max(10, iw-18)), sText),
			S(fit(nStr, 8), nSt),
		))
	}
	bc := cBorder
	if focused {
		bc = cBrand
	}
	return box("² proyectos", fmt.Sprintf("%d", len(projs)), scrollWindow(rows, st.projCur, h-2), w, h, bc, cText)
}

func (a *app) boxTargetsB(w, h int) string {
	st := &a.b
	focused := st.focus == paneBTargets && a.form == nil && a.dlg == nil
	tgs := a.store.visibleTargets("")
	iw := w - 2
	var rows []string
	rows = append(rows, rowLine(iw, st.targetCur == 0, focused, cInfo, S("* ", sInfo), S("todos los targets", sText)))
	for i, t := range tgs {
		dot := S("● ", sOK)
		if t.state == tgUnreachable {
			dot = S("✗ ", sDanger)
		} else if t.retrying {
			dot = S("◌ ", sInfo)
		}
		tot, run := a.store.targetWSCounts(t.id)
		info := fmt.Sprintf("%d ws (%d●)", tot, run)
		if t.state == tgUnreachable {
			info = "sin respuesta"
		}
		rows = append(rows, rowLine(iw, st.targetCur == i+1, focused, cInfo,
			dot,
			S(fit(t.id, max(10, iw-20)), sText),
			S(info, sSub),
		))
	}
	bc := cBorder
	if focused {
		bc = cBrand
	}
	return box("³ targets", fmt.Sprintf("%d", len(tgs)), scrollWindow(rows, st.targetCur, h-2), w, h, bc, cText)
}

func (a *app) boxIdentitiesB(w, h int) string {
	st := &a.b
	focused := st.focus == paneBIdentities && a.form == nil && a.dlg == nil
	idns := a.store.visibleIdentities("")
	iw := w - 2
	var rows []string
	for i, idn := range idns {
		dot := S("○ ", sMuted)
		if idn.agentLoaded {
			dot = S("● ", sOK)
		}
		rows = append(rows, rowLine(iw, st.identCur == i, focused, cMauve,
			dot,
			S(fit(idn.id, max(10, iw-18)), sText),
			S(fmt.Sprintf("%d llave(s)", len(idn.keys)), sMuted),
		))
	}
	if len(rows) == 0 {
		rows = []string{"  " + sMuted.Render("Sin identidades visibles.")}
	}
	bc := cBorder
	if focused {
		bc = cBrand
	}
	return box("⁴ identidades", fmt.Sprintf("%d", len(idns)), scrollWindow(rows, st.identCur, h-2), w, h, bc, cText)
}

func (a *app) rightPaneB(w, h int) string {
	st := &a.b
	iw := w - 2
	var title string
	var border = cInfo
	var lines []string

	switch st.focus {
	case paneBWorkspaces:
		idx := a.selectedWSIndexB()
		if idx < 0 {
			return box("workspace", "", []string{"", "  " + sMuted.Render("Sin workspaces visibles. Pulsa n para crear uno.")}, w, h, cBorder, cSub)
		}
		ws := a.store.workspaces[idx]
		p, _ := a.store.projectByID(ws.project)
		border = projectColor(p.icon)
		title = "workspace · " + ws.name
		tabs := []string{"Resumen", "Repos", "Cuentas", "Experiencia"}
		lines = append(lines, renderSubTabs(tabs, st.rightTab[paneBWorkspaces], iw), "")
		switch st.rightTab[paneBWorkspaces] {
		case 0:
			wsBadge := wsStateBadge(ws)
			winBadge := wsWindowBadge(ws)
			meta := []string{
				fg(border).Bold(true).Render(ws.name),
				wsBadge.st.Render(wsBadge.t) + "  " + winBadge.st.Render(winBadge.t),
				sSub.Render("proyecto ") + sText.Render(ws.project) + sSub.Render(" · target ") + sText.Render(ws.target),
				sSub.Render("identidad ") + sText.Render(ws.identity) + sSub.Render(" · experiencia ") + sText.Render(ws.experience),
			}
			lines = append(lines, headerWithIcon(p.icon, a.gfx, meta, iw)...)
			if ws.windows > 0 {
				lines = append(lines, "", "  "+sInfo.Render("▣ Ya tiene ventana abierta: Enter enfoca su panel TUI."))
			}
			lines = append(lines, renderWSReposDetail(ws, iw)...)
		case 1:
			lines = append(lines, renderWSReposDetail(ws, iw)...)
			lines = append(lines, "", "  "+keyCap("r", cBrand)+" "+sSub.Render("revisar estado Git ahora"))
		case 2:
			lines = append(lines, renderWSAccountsDetail(&a.store, ws, iw)...)
		case 3:
			lines = append(lines, renderWSExperienceDetail(ws, iw)...)
		}

	case paneBProjects:
		p, ok := a.selectedProjectB()
		if !ok {
			title = "catálogo · todos los proyectos"
			lines = append(lines, "", "  "+sBold.Render("Resumen de proyectos visibles"), "")
			for _, pr := range a.store.visibleProjects("") {
				miseSt := sOK
				if pr.miseStatus != "al día" {
					miseSt = sWarn
				}
				lines = append(lines, "  "+fg(projectColor(pr.icon)).Render("■ ")+sBold.Render(fit(pr.id, 14))+sSub.Render(fit(strings.Join(pr.labels, ","), 12))+miseSt.Render(pr.miseStatus))
			}
			lines = append(lines, "", "  "+keyCap("n", cBrand)+" "+sSub.Render("crear proyecto nuevo sin tocar TOML"))
			return box(title, "", lines, w, h, cBorder, cText)
		}
		border = projectColor(p.icon)
		title = "proyecto · " + p.id
		tabs := []string{"Resumen", "Repos y Mise", "Workspaces"}
		lines = append(lines, renderSubTabs(tabs, st.rightTab[paneBProjects], iw), "")
		switch st.rightTab[paneBProjects] {
		case 0:
			meta := []string{
				fg(border).Bold(true).Render(p.id),
				sSub.Render("labels      ") + sText.Render(orDash(strings.Join(p.labels, ", "))),
				sSub.Render("identidades ") + sText.Render(strings.Join(p.identities, ", ")),
				sSub.Render("mise        ") + sText.Render(p.miseStatus),
			}
			lines = append(lines, headerWithIcon(p.icon, a.gfx, meta, iw)...)
			lines = append(lines, "", "  "+keyCap("e", cInfo)+" "+sSub.Render("editar proyecto")+"   "+keyCap("L", cBrand)+" "+sSub.Render("project lock")+"   "+keyCap("n", cOK)+" "+sSub.Render("nuevo proyecto"))
		case 1:
			lines = append(lines, section("repositorios", "", iw), "")
			for i, r := range p.repos {
				tag := ""
				if i == 0 {
					tag = " " + sBrand.Render("principal")
				}
				lines = append(lines, "  "+sText.Render(tail(r, max(12, iw-16)))+tag)
			}
			lines = append(lines, "", section("herramientas mise", p.miseStatus, iw), "")
			for _, tl := range p.miseTools {
				lines = append(lines, "  "+sSub.Render("· "+tl))
			}
		case 2:
			lines = append(lines, section("workspaces", "", iw), "")
			cnt := 0
			for _, ws := range a.store.workspaces {
				if ws.project == p.id {
					cnt++
					lines = append(lines, "  "+wsStateDot(ws).st.Render(wsStateDot(ws).t)+" "+sBold.Render(fit(ws.name, 16))+sSub.Render(fit(ws.target, 12))+wsWindowBadge(ws).st.Render(wsWindowBadge(ws).t))
				}
			}
			if cnt == 0 {
				lines = append(lines, "  "+sMuted.Render("Sin workspaces todavía. Pulsa Enter para crear el primero."))
			}
		}

	case paneBTargets:
		t, ok := a.selectedTargetB()
		if !ok {
			title = "máquinas · todos los targets"
			lines = append(lines, "", "  "+sBold.Render("Estado de tus máquinas"), "")
			for _, tg := range a.store.visibleTargets("") {
				ts := targetStateSeg(tg)
				lines = append(lines, "  "+sBold.Render(fit(tg.id, 13))+ts.st.Render(fit(ts.t, 16))+sSub.Render("exp "+tg.experience))
			}
			lines = append(lines, "", "  "+keyCap("n", cBrand)+" "+sSub.Render("agregar target nuevo al catálogo"))
			return box(title, "", lines, w, h, cBorder, cText)
		}
		title = "target · " + t.id
		tabs := []string{"Salud", "Agentes", "Experiencia"}
		lines = append(lines, renderSubTabs(tabs, st.rightTab[paneBTargets], iw), "")
		switch st.rightTab[paneBTargets] {
		case 0:
			ts := targetStateSeg(t)
			conn := "ssh " + t.sshAlias
			if t.isLocal {
				conn = "esta máquina (local.toml)"
			}
			lines = append(lines,
				"  "+sBold.Render(t.id)+"  "+ts.st.Render(ts.t),
				"  "+sSub.Render("acceso ")+sText.Render(conn),
				"  "+sSub.Render("raíz   ")+sText.Render(t.root),
				"  "+sSub.Render("docker ")+sText.Render(t.dockerVer),
			)
			if t.errDetail != "" {
				lines = append(lines, "", "  "+sDanger.Render("✗ "+t.errDetail), "  "+keyCap("r", cBrand)+" "+sSub.Render("reintentar conexión SSH"))
			}
			lines = append(lines, "", "  "+keyCap("e", cInfo)+" "+sSub.Render("editar target")+"   "+keyCap("n", cOK)+" "+sSub.Render("agregar target"))
		case 1:
			lines = append(lines, section("agentes en "+t.id, "solo lectura en ws", iw), "")
			for _, ag := range t.agents {
				badge := sOK.Render("✓ al día")
				if ag.hasUpgrade() {
					badge = sBrand.Render("↑ " + ag.latest)
				}
				lines = append(lines, "  "+sBold.Render(fit(ag.name, 10))+sText.Render(fit(ag.version, 10))+badge)
			}
			lines = append(lines, "", "  "+keyCap("u", cBrand)+" "+sSub.Render("yoby agent upgrade --target "+t.id))
		case 2:
			lines = append(lines, section("experiencia en "+t.id, "", iw), "")
			lines = append(lines, "  "+sSub.Render("actual     ")+sBold.Render("experience-"+t.experience))
			lines = append(lines, "  "+sSub.Render("disponible ")+sBrand.Render("experience-"+t.expLatest))
			if t.experience != t.expLatest {
				lines = append(lines, "", "  "+keyCap("u", cBrand)+" "+sSub.Render("yoby experience upgrade --target "+t.id))
			}
		}

	case paneBIdentities:
		idn, ok := a.selectedIdentityB()
		if !ok {
			return box("identidad", "", []string{"", "  " + sMuted.Render("Sin identidades visibles.")}, w, h, cBorder, cSub)
		}
		border = cMauve
		title = "identidad · " + idn.id
		tabs := []string{"Llaves y Git", "Proyectos y Cuentas"}
		lines = append(lines, renderSubTabs(tabs, st.rightTab[paneBIdentities], iw), "")
		switch st.rightTab[paneBIdentities] {
		case 0:
			lines = append(lines,
				"  "+sBold.Render(idn.id),
				"  "+sSub.Render("git.name  ")+sText.Render(orDash(idn.gitName)),
				"  "+sSub.Render("git.email ")+sText.Render(orDash(idn.gitEmail)),
				"",
				section("llaves SSH", "", iw),
				"",
			)
			for _, kp := range idn.keys {
				lines = append(lines, "  "+sText.Render("· "+kp))
			}
			lines = append(lines, "", "  "+keyCap("e", cInfo)+" "+sSub.Render("editar identidad")+"   "+keyCap("n", cOK)+" "+sSub.Render("nueva identidad"))
		case 1:
			lines = append(lines, section("proyectos permitidos", "", iw), "")
			for _, pid := range a.store.identityProjects(idn.id) {
				lines = append(lines, "  "+sText.Render("· "+pid))
			}
			lines = append(lines, "", section("cuentas de agentes", "", iw), "")
			for _, accIdx := range a.store.visibleAccounts("") {
				acc := a.store.accounts[accIdx]
				if acc.identity == idn.id {
					mark := sMuted.Render("○ ")
					if acc.active {
						mark = sOK.Render("● ")
					}
					lines = append(lines, "  "+mark+sText.Render(fit(acc.agent, 9))+sSub.Render(fit(acc.name, 15))+sMuted.Render("@"+acc.target))
				}
			}
		}
	}

	return box(title, "[ ] pestaña", lines, w, h, border, border)
}

func (a *app) bottomBarB() string {
	st := &a.b
	if st.searching {
		return keyBar(a.w, "BUSCAR", cInfo, [][2]string{{"⏎", "fijar"}, {"Esc", "limpiar"}}, a.flash, a.flashDanger)
	}
	var hints [][2]string
	switch st.focus {
	case paneBWorkspaces:
		if idx := a.selectedWSIndexB(); idx >= 0 {
			ws := a.store.workspaces[idx]
			if ws.windows > 0 {
				hints = append(hints, [2]string{"⏎", "ir a ventana"})
			} else if ws.state == wsStopped {
				hints = append(hints, [2]string{"⏎", "arrancar"})
			} else {
				hints = append(hints, [2]string{"⏎", "abrir"})
			}
		}
		hints = append(hints, [2]string{"[ ]", "tabs"}, [2]string{"s", "apagar"}, [2]string{"d", "borrar"}, [2]string{"n", "nuevo"}, [2]string{"1-4", "panel"}, [2]string{"/", "buscar"}, [2]string{"?", "ayuda"})
	case paneBProjects:
		hints = [][2]string{{"⏎", "workspaces"}, {"n", "nuevo"}, {"e", "editar"}, {"L", "lock"}, {"d", "borrar"}, {"[ ]", "tabs"}, {"?", "ayuda"}}
	case paneBTargets:
		hints = [][2]string{{"⏎", "workspaces"}, {"n", "nuevo"}, {"e", "editar"}, {"r", "probar"}, {"u", "upgrade"}, {"[ ]", "tabs"}, {"?", "ayuda"}}
	case paneBIdentities:
		hints = [][2]string{{"n", "nueva"}, {"e", "editar"}, {"d", "borrar"}, {"[ ]", "tabs"}, {"?", "ayuda"}}
	}
	return keyBar(a.w, "NORMAL", cBrand, hints, a.flash, a.flashDanger)
}
