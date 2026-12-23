package main

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// Modelo C: estilo btop/htop + paleta de comandos (Space) + modo Catálogo (Tab).
// Separa conscientemente la operación diaria de workspaces (franja de targets,
// tabla agrupable y franja inferior compacta) de la administración de entidades
// del catálogo (proyectos, targets, identidades, agentes/cuentas y perfil).

type groupModeC int

const (
	groupLastUsed groupModeC = iota
	groupByProject
	groupByTarget
)

var groupNamesC = []string{"último uso", "por proyecto", "por target"}

type catSectionC int

const (
	catProjects catSectionC = iota
	catTargets
	catIdentities
	catAgents
	catProfile
)

var catNamesC = []string{"Proyectos", "Targets", "Identidades", "Agentes", "Perfil"}

type stateC struct {
	catalogMode  bool // false = OPERAR, true = CATÁLOGO
	wsCur        int
	group        groupModeC
	projFilter   string
	targetFilter string
	searching    bool
	query        string

	// Modo CATÁLOGO
	catSec      catSectionC
	catRailLock bool // true = foco en riel izquierdo, false = foco en tabla derecha
	catCur      [5]int
}

func (a *app) clampC() {
	s := &a.store
	st := &a.c
	if st.projFilter != "" {
		if p, ok := s.projectByID(st.projFilter); !ok || !s.projectMatchesLabels(p) {
			st.projFilter = ""
		}
	}
	if st.targetFilter != "" {
		found := false
		for _, t := range s.visibleTargets("") {
			if t.id == st.targetFilter {
				found = true
				break
			}
		}
		if !found {
			st.targetFilter = ""
		}
	}
	vis := a.orderedWorkspacesC()
	if len(vis) == 0 {
		st.wsCur = 0
	} else {
		st.wsCur = max(0, min(st.wsCur, len(vis)-1))
	}

	lens := [5]int{
		len(s.visibleProjects("")),
		len(s.visibleTargets("")),
		len(s.visibleIdentities("")),
		len(s.visibleAccounts("")),
		1,
	}
	for i := range lens {
		if lens[i] == 0 {
			st.catCur[i] = 0
		} else {
			st.catCur[i] = max(0, min(st.catCur[i], lens[i]-1))
		}
	}
}

func (a *app) orderedWorkspacesC() []int {
	vis := a.store.visibleWorkspaces(a.c.projFilter, a.c.targetFilter, a.c.query)
	switch a.c.group {
	case groupByProject:
		slices.SortStableFunc(vis, func(i, j int) int {
			return strings.Compare(a.store.workspaces[i].project, a.store.workspaces[j].project)
		})
	case groupByTarget:
		slices.SortStableFunc(vis, func(i, j int) int {
			return strings.Compare(a.store.workspaces[i].target, a.store.workspaces[j].target)
		})
	}
	return vis
}

func (a *app) selectedWSIndexC() int {
	vis := a.orderedWorkspacesC()
	if len(vis) == 0 || a.c.wsCur >= len(vis) {
		return -1
	}
	return vis[a.c.wsCur]
}

func (a *app) handleKeyC(k tea.KeyPressMsg) tea.Cmd {
	st := &a.c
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
		a.clampC()
		return nil
	}

	if key == "tab" {
		st.catalogMode = !st.catalogMode
		st.catRailLock = false
		a.clampC()
		return nil
	}

	if !st.catalogMode {
		return a.handleKeyOperateC(key)
	}
	return a.handleKeyCatalogC(key)
}

func (a *app) handleKeyOperateC(key string) tea.Cmd {
	st := &a.c
	switch key {
	case "j", "down":
		st.wsCur++
	case "k", "up":
		st.wsCur--
	case "/":
		st.searching = true
	case "g":
		st.group = (st.group + 1) % 3
		a.setFlash("Agrupación: "+groupNamesC[st.group], false)
	case "p":
		projs := a.store.visibleProjects("")
		if len(projs) == 0 {
			st.projFilter = ""
		} else if st.projFilter == "" {
			st.projFilter = projs[0].id
		} else {
			idx := slices.IndexFunc(projs, func(p project) bool { return p.id == st.projFilter })
			if idx < 0 || idx+1 >= len(projs) {
				st.projFilter = ""
			} else {
				st.projFilter = projs[idx+1].id
			}
		}
		st.wsCur = 0
	case "t":
		tgs := a.store.visibleTargets("")
		if len(tgs) == 0 {
			st.targetFilter = ""
		} else if st.targetFilter == "" {
			st.targetFilter = tgs[0].id
		} else {
			idx := slices.IndexFunc(tgs, func(t target) bool { return t.id == st.targetFilter })
			if idx < 0 || idx+1 >= len(tgs) {
				st.targetFilter = ""
			} else {
				st.targetFilter = tgs[idx+1].id
			}
		}
		st.wsCur = 0
	case "esc":
		st.query, st.projFilter, st.targetFilter = "", "", ""
	case "enter":
		if idx := a.selectedWSIndexC(); idx >= 0 {
			return a.startOpenWorkspace(idx, false)
		}
	case "o":
		if idx := a.selectedWSIndexC(); idx >= 0 {
			return a.startOpenWorkspace(idx, true)
		}
	case "s":
		if idx := a.selectedWSIndexC(); idx >= 0 {
			w := a.store.workspaces[idx]
			if w.state == wsRunning && !w.isBusy() {
				a.dlg = newStopWSDialog(w)
			}
		}
	case "d":
		if idx := a.selectedWSIndexC(); idx >= 0 {
			a.dlg = newDeleteWSDialog(a.store.workspaces[idx])
		}
	case "n":
		a.form = newWorkspaceForm(&a.store, st.projFilter, st.targetFilter)
	case "r":
		if idx := a.selectedWSIndexC(); idx >= 0 {
			w := &a.store.workspaces[idx]
			if w.state == wsUnknown {
				return a.retryTarget(w.target)
			}
			w.reviewed = "ahora"
			a.setFlash("Repositorios de "+w.name+" revisados", false)
		}
	case "u":
		if idx := a.selectedWSIndexC(); idx >= 0 {
			a.upgradeWorkspaceExperience(idx)
		}
	case "c":
		if idx := a.selectedWSIndexC(); idx >= 0 {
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
	a.clampC()
	return nil
}

func (a *app) handleKeyCatalogC(key string) tea.Cmd {
	st := &a.c
	switch key {
	case "1":
		st.catSec, st.catRailLock = catProjects, false
	case "2":
		st.catSec, st.catRailLock = catTargets, false
	case "3":
		st.catSec, st.catRailLock = catIdentities, false
	case "4":
		st.catSec, st.catRailLock = catAgents, false
	case "5":
		st.catSec, st.catRailLock = catProfile, false
	case "h", "left":
		st.catRailLock = true
	case "l", "right":
		st.catRailLock = false
	case "esc":
		st.catalogMode = false
	case "j", "down":
		if st.catRailLock {
			st.catSec = min(catProfile, st.catSec+1)
		} else {
			st.catCur[st.catSec]++
		}
	case "k", "up":
		if st.catRailLock {
			st.catSec = max(catProjects, st.catSec-1)
		} else {
			st.catCur[st.catSec]--
		}
	case "n":
		switch st.catSec {
		case catProjects:
			a.form = newProjectForm(&a.store, "")
		case catTargets:
			a.form = newTargetForm(&a.store, "")
		case catIdentities:
			a.form = newIdentityForm(&a.store, "")
		case catAgents:
			a.setFlash("Nueva cuenta: yoby agent account use --new", false)
		case catProfile:
			a.store.profile.lockStatus = "al día"
			a.setFlash("yoby profile lock ejecutado", false)
		}
	case "e":
		switch st.catSec {
		case catProjects:
			projs := a.store.visibleProjects("")
			if len(projs) > 0 {
				a.form = newProjectForm(&a.store, projs[st.catCur[catProjects]].id)
			}
		case catTargets:
			tgs := a.store.visibleTargets("")
			if len(tgs) > 0 {
				a.form = newTargetForm(&a.store, tgs[st.catCur[catTargets]].id)
			}
		case catIdentities:
			idns := a.store.visibleIdentities("")
			if len(idns) > 0 {
				a.form = newIdentityForm(&a.store, idns[st.catCur[catIdentities]].id)
			}
		}
	case "enter":
		if st.catRailLock {
			st.catRailLock = false
			return nil
		}
		switch st.catSec {
		case catProjects:
			projs := a.store.visibleProjects("")
			if len(projs) > 0 {
				p := projs[st.catCur[catProjects]]
				if a.store.projectWSCount(p.id) == 0 {
					a.form = newWorkspaceForm(&a.store, p.id, "")
				} else {
					st.projFilter, st.targetFilter = p.id, ""
					st.catalogMode = false
				}
			}
		case catTargets:
			tgs := a.store.visibleTargets("")
			if len(tgs) > 0 {
				st.targetFilter, st.projFilter = tgs[st.catCur[catTargets]].id, ""
				st.catalogMode = false
			}
		case catIdentities:
			idns := a.store.visibleIdentities("")
			if len(idns) > 0 {
				a.form = newIdentityForm(&a.store, idns[st.catCur[catIdentities]].id)
			}
		case catAgents:
			accs := a.store.visibleAccounts("")
			if len(accs) > 0 {
				accIdx := accs[st.catCur[catAgents]]
				if !a.store.accounts[accIdx].active {
					a.dlg = newSwitchAccountDialog(&a.store, accIdx)
				} else {
					a.setFlash(a.store.accounts[accIdx].name+" ya está activa", false)
				}
			}
		case catProfile:
			a.store.profile.lockStatus = "al día"
			a.setFlash("yoby profile lock · lockfile verificado", false)
		}
	case "d":
		switch st.catSec {
		case catProjects:
			projs := a.store.visibleProjects("")
			if len(projs) > 0 {
				p := projs[st.catCur[catProjects]]
				if n := a.store.projectWSCount(p.id); n > 0 {
					a.setFlash(fmt.Sprintf("%s tiene %d workspace(s)", p.id, n), true)
				} else {
					a.dlg = newDeleteEntityDialog("proyecto", p.id)
				}
			}
		case catTargets:
			tgs := a.store.visibleTargets("")
			if len(tgs) > 0 {
				t := tgs[st.catCur[catTargets]]
				if n := a.store.targetAllWSCount(t.id); n > 0 {
					a.setFlash(fmt.Sprintf("%s tiene %d workspace(s)", t.id, n), true)
				} else {
					a.dlg = newDeleteEntityDialog("target", t.id)
				}
			}
		case catIdentities:
			idns := a.store.visibleIdentities("")
			if len(idns) > 0 {
				idn := idns[st.catCur[catIdentities]]
				if n := a.store.identityAllProjectsCount(idn.id); n > 0 {
					a.setFlash(fmt.Sprintf("%s está en uso por %d proyecto(s)", idn.id, n), true)
				} else {
					a.dlg = newDeleteEntityDialog("identidad", idn.id)
				}
			}
		}
	case "r":
		if st.catSec == catTargets {
			tgs := a.store.visibleTargets("")
			if len(tgs) > 0 {
				return a.retryTarget(tgs[st.catCur[catTargets]].id)
			}
		}
	case "u":
		if st.catSec == catTargets {
			tgs := a.store.visibleTargets("")
			if len(tgs) > 0 {
				a.upgradeTargetExperience(tgs[st.catCur[catTargets]].id)
			}
		} else if st.catSec == catAgents {
			accs := a.store.visibleAccounts("")
			if len(accs) > 0 {
				a.upgradeTargetAgents(a.store.accounts[accs[st.catCur[catAgents]]].target)
			}
		}
	case "L":
		if st.catSec == catProjects {
			projs := a.store.visibleProjects("")
			if len(projs) > 0 {
				a.lockProjectMise(projs[st.catCur[catProjects]].id)
			}
		}
	}
	a.clampC()
	return nil
}

func (a *app) viewC() string {
	a.clampC()
	st := &a.c

	// Barra superior: marca + selector de 2 modos (OPERAR ⇄ CATÁLOGO) + labels + paleta
	opPill := sSub.Render(" OPERAR ")
	catPill := sSub.Render(" CATÁLOGO ")
	if !st.catalogMode {
		opPill = chip("OPERAR", cBrand)
	} else {
		catPill = chip("CATÁLOGO", cOK)
	}
	left := []seg{P(pill("yoby", cBrand)), S(" ", sText), P(opPill), S("⇄", sMuted), P(catPill), S(" ", sMuted), S("Tab", sMuted)}
	var right []seg
	if a.store.hasLabelFilter() {
		right = append(right, S(" f ", sMuted), P(chip("#"+strings.Join(a.store.activeLabelList(), ","), cOK)))
	} else {
		right = append(right, S(" f ", sBrand), S("todas ", sSub))
	}
	right = append(right, S(" ", sMuted), P(chip("C · btop+paleta", cOK)))
	topBar := bar(a.w, left, right)

	bodyH := a.h - 2
	if st.catalogMode {
		return topBar + "\n" + a.viewCatalogC(bodyH) + "\n" + a.bottomBarC()
	}
	return topBar + "\n" + a.viewOperateC(bodyH) + "\n" + a.bottomBarC()
}

func (a *app) viewOperateC(bodyH int) string {
	st := &a.c
	focused := a.form == nil && a.dlg == nil

	// 1) Franja compacta de Targets (estilo btop header, sin CPU falsa)
	tgs := a.store.visibleTargets("")
	var targetParts []string
	for _, t := range tgs {
		tot, run := a.store.targetWSCounts(t.id)
		dot := sOK.Render("●")
		info := sSub.Render(fmt.Sprintf("%d ws (%d●)", tot, run))
		if t.state == tgUnreachable {
			dot = sDanger.Render("✗")
			if a.w < 96 {
				info = sDanger.Render("caído")
			} else {
				info = sDanger.Render("sin respuesta")
			}
		} else if t.experience != t.expLatest {
			info = info + " " + sBrand.Render("exp↑")
		}
		name := sBold.Render(t.id)
		if st.targetFilter == t.id {
			name = chip(t.id, cInfo)
		}
		targetParts = append(targetParts, dot+" "+name+" "+info)
	}
	sep := "   │   "
	if a.w < 96 {
		sep = " │ "
	}
	targetStrip := box("targets · t filtrar", fmt.Sprintf("%d máquinas", len(tgs)), []string{"  " + strings.Join(targetParts, sep)}, a.w, 3, cBorder, cSub)

	// 2) Franja inferior compacta de detalle del workspace seleccionado (6 líneas)
	detailH := 6
	if bodyH < 20 {
		detailH = 4
	}
	listH := max(6, bodyH-3-detailH)

	// 3) Lista principal de Workspaces (agrupable con `g`)
	vis := a.orderedWorkspacesC()
	iw := a.w - 2
	title := "workspaces · " + groupNamesC[st.group]
	if st.projFilter != "" {
		title += " · proyecto:" + st.projFilter
	}
	if st.targetFilter != "" {
		title += " · target:" + st.targetFilter
	}
	if st.searching {
		title += "  / " + tail(st.query, 20) + "█"
	} else if st.query != "" {
		title += "  / " + tail(st.query, 20)
	}

	var rows []string
	var curRowLine int
	lastGroup := ""
	for i, idx := range vis {
		ws := a.store.workspaces[idx]
		p, _ := a.store.projectByID(ws.project)
		if st.group == groupByProject && ws.project != lastGroup {
			lastGroup = ws.project
			rows = append(rows, "  "+fg(projectColor(p.icon)).Bold(true).Render("■ "+ws.project)+" "+sMuted.Render("("+strings.Join(p.labels, ",")+")"))
		} else if st.group == groupByTarget && ws.target != lastGroup {
			lastGroup = ws.target
			rows = append(rows, "  "+sInfo.Bold(true).Render("@ "+ws.target))
		}
		sel := i == st.wsCur
		if sel {
			curRowLine = len(rows)
		}
		pend := S("  ", sMuted)
		if ws.hasPending() {
			pend = S("! ", sWarn.Bold(true))
		}
		expS := S(fit(ws.experience, 6), sMuted)
		if ws.expUpgrade != "" {
			expS = S(fit(ws.experience+"↑", 6), sBrand)
		}
		if iw >= 96 {
			rows = append(rows, rowLine(iw, sel, focused, projectColor(p.icon),
				S(fit(ws.name, 16), sBold), pend,
				S("■ ", fg(projectColor(p.icon))), S(fit(ws.project, 10), sText),
				S(fit(ws.target, 10), targetNameStyle(a.store, ws.target)),
				S(fit(ws.branch, 16), sMuted), S("  ", sMuted),
				S(fit(wsStateBadge(ws).t, 14), wsStateBadge(ws).st),
				S(fit(wsWindowBadge(ws).t, 15), wsWindowBadge(ws).st),
				expS,
				S(ws.lastUsed, sSub),
			))
		} else {
			rows = append(rows, rowLine(iw, sel, focused, projectColor(p.icon),
				S(fit(ws.name, 15), sBold), pend,
				S("■ ", fg(projectColor(p.icon))), S(fit(ws.project, 9), sText),
				S(fit(ws.target, 10), targetNameStyle(a.store, ws.target)),
				S(fit(wsStateBadge(ws).t, 13), wsStateBadge(ws).st),
				wsWindowBadge(ws),
			))
		}
	}
	if len(rows) == 0 {
		rows = []string{"", "  " + sMuted.Render("Sin workspaces visibles. Pulsa n para crear o Esc para limpiar filtros.")}
	}
	bc := cBorder
	if focused {
		bc = cBrand
	}
	listBox := box(title, fmt.Sprintf("%d/%d", min(st.wsCur+1, len(vis)), len(vis)), scrollWindow(rows, curRowLine, listH-2), a.w, listH, bc, cText)

	// Render de franja inferior compacta
	detailBox := a.detailStripC(a.w, detailH)
	return targetStrip + "\n" + listBox + "\n" + detailBox
}

func (a *app) detailStripC(w, h int) string {
	idx := a.selectedWSIndexC()
	if idx < 0 {
		return box("selección", "", []string{"  " + sMuted.Render("Sin workspace seleccionado.")}, w, h, cBorder, cSub)
	}
	ws := a.store.workspaces[idx]
	p, _ := a.store.projectByID(ws.project)
	border := projectColor(p.icon)

	// Resumen en una línea de repos
	var repoBits []string
	for _, r := range ws.repos {
		if r.pending() {
			repoBits = append(repoBits, sWarn.Render(fmt.Sprintf("%s (%d mod, %d↑, %d st)", r.name, r.changes, r.unpushed, r.stashes)))
		} else {
			repoBits = append(repoBits, sOK.Render(r.name+" ✓"))
		}
	}
	// Cuenta activa del perfil+target
	accStr := "sin cuenta guardada"
	for _, accIdx := range a.store.visibleAccounts("") {
		acc := a.store.accounts[accIdx]
		if acc.target == ws.target && acc.identity == ws.identity && acc.active {
			accStr = fmt.Sprintf("%s: %s", acc.agent, acc.name)
			break
		}
	}
	winNote := "sin ventana abierta (Enter abre)"
	if ws.windows > 0 {
		winNote = "▣ ventana activa (Enter enfoca su panel TUI)"
	}
	expNote := "exp " + ws.experience
	if ws.expUpgrade != "" {
		expNote += " → " + ws.expUpgrade + " (u actualizar)"
	}

	if h <= 4 {
		lines := []string{
			"  " + fg(border).Bold(true).Render(ws.name) + "  " + sSub.Render(ws.project+" @ "+ws.target+" · "+ws.identity) + "  " + sInfo.Render(winNote),
			"  " + sSub.Render("repos: ") + strings.Join(repoBits, "  ·  ") + "   " + sSub.Render("cuenta: ") + sText.Render(accStr),
		}
		return box("detalle · "+ws.name, expNote, lines, w, h, border, border)
	}

	meta := []string{
		fg(border).Bold(true).Render(ws.name) + "   " + wsStateBadge(ws).st.Render(wsStateBadge(ws).t) + "   " + sInfo.Render(winNote),
		sSub.Render("proyecto ") + sText.Render(ws.project) + sSub.Render(" · target ") + sText.Render(ws.target) + sSub.Render(" · identidad ") + sText.Render(ws.identity) + sSub.Render(" · ") + sMuted.Render(expNote),
		sSub.Render("repos    ") + strings.Join(repoBits, "  ·  "),
		sSub.Render("agentes  ") + sText.Render(accStr) + sMuted.Render("   (c rotar cuenta · Space paleta)"),
	}
	lines := headerWithIcon(p.icon, a.gfx, meta, w-2)
	return box("detalle · "+ws.name, "Space paleta · Tab catálogo", lines, w, h, border, border)
}

func (a *app) viewCatalogC(bodyH int) string {
	st := &a.c
	focused := a.form == nil && a.dlg == nil
	railW := 24
	if a.w < 90 {
		railW = 20
	}
	mainW := a.w - railW

	// Riel izquierdo de categorías del catálogo
	counts := [5]string{
		fmt.Sprintf("%d", len(a.store.visibleProjects(""))),
		fmt.Sprintf("%d", len(a.store.visibleTargets(""))),
		fmt.Sprintf("%d", len(a.store.visibleIdentities(""))),
		fmt.Sprintf("%d", len(a.store.visibleAccounts(""))),
		"1",
	}
	var railRows []string
	for i, name := range catNamesC {
		sel := catSectionC(i) == st.catSec
		railRows = append(railRows, rowLine(railW-2, sel, focused && st.catRailLock, cOK,
			S(fmt.Sprintf("%d ", i+1), sMuted),
			S(fit(name, railW-10), sBold),
			S(counts[i], sSub),
		))
	}
	railBC := cBorder
	if focused && st.catRailLock {
		railBC = cOK
	}
	railBox := box("catálogo", "1-5", railRows, railW, bodyH, railBC, cOK)

	// Panel derecho de administración de la entidad elegida
	mainBC := cBorder
	if focused && !st.catRailLock {
		mainBC = cOK
	}
	iw := mainW - 2
	var lines []string
	var title string

	switch st.catSec {
	case catProjects:
		title = "proyectos · crear y editar sin TOML"
		projs := a.store.visibleProjects("")
		lines = append(lines, "  "+sMuted.Render(fit("PROYECTO", 14)+fit("LABELS", 12)+fit("WS", 4)+fit("IDENTIDADES", 19)+"MISE"), "  "+fg(cBorder).Render(strings.Repeat("─", max(0, iw-4))))
		for i, p := range projs {
			sel := i == st.catCur[catProjects]
			miseSt := sOK
			if p.miseStatus != "al día" {
				miseSt = sWarn
			}
			lines = append(lines, rowLine(iw, sel, focused && !st.catRailLock, projectColor(p.icon),
				S("■ ", fg(projectColor(p.icon))), S(fit(p.id, 12), sBold),
				S(fit(strings.Join(p.labels, ","), 12), sSub),
				S(fit(fmt.Sprintf("%d", a.store.projectWSCount(p.id)), 4), sText),
				S(fit(strings.Join(p.identities, ","), 17), sText), S("  ", sMuted),
				S(p.miseStatus, miseSt),
			))
		}
		if len(projs) > 0 {
			p := projs[st.catCur[catProjects]]
			lines = append(lines, "", section("ficha · "+p.id, projectIconName(p.icon), iw))
			for i, r := range p.repos {
				tag := ""
				if i == 0 {
					tag = " " + sBrand.Render("principal")
				}
				lines = append(lines, "  "+sSub.Render("repo  ")+sText.Render(tail(r, max(10, iw-18)))+tag)
			}
			lines = append(lines, "  "+sSub.Render("tools ")+sText.Render(orDash(strings.Join(p.miseTools, ", "))))
		}

	case catTargets:
		title = "targets · máquinas locales y SSH"
		tgs := a.store.visibleTargets("")
		lines = append(lines, "  "+sMuted.Render(fit("TARGET", 12)+fit("ACCESO", 15)+fit("ESTADO", 16)+fit("EXP", 8)+"RAÍZ"), "  "+fg(cBorder).Render(strings.Repeat("─", max(0, iw-4))))
		for i, t := range tgs {
			sel := i == st.catCur[catTargets]
			acc := "ssh " + t.sshAlias
			if t.isLocal {
				acc = "esta máquina"
			}
			ts := targetStateSeg(t)
			lines = append(lines, rowLine(iw, sel, focused && !st.catRailLock, cInfo,
				S(fit(t.id, 12), sBold),
				S(fit(acc, 15), sSub),
				S(fit(ts.t, 16), ts.st),
				S(fit(t.experience, 8), sText),
				S(t.root, sMuted),
			))
		}

	case catIdentities:
		title = "identidades · llaves SSH y Git"
		idns := a.store.visibleIdentities("")
		lines = append(lines, "  "+sMuted.Render(fit("IDENTIDAD", 15)+fit("LLAVES", 8)+fit("GIT EMAIL", 24)+"PROYECTOS"), "  "+fg(cBorder).Render(strings.Repeat("─", max(0, iw-4))))
		for i, idn := range idns {
			sel := i == st.catCur[catIdentities]
			lines = append(lines, rowLine(iw, sel, focused && !st.catRailLock, cMauve,
				S(fit(idn.id, 15), sBold),
				S(fit(fmt.Sprintf("%d", len(idn.keys)), 8), sText),
				S(fit(idn.gitEmail, 24), sSub),
				S(orDash(strings.Join(a.store.identityProjects(idn.id), ", ")), sSub),
			))
		}
		if len(idns) > 0 {
			idn := idns[st.catCur[catIdentities]]
			lines = append(lines, "", section("llaves de "+idn.id, idn.gitName, iw))
			for _, kp := range idn.keys {
				lines = append(lines, "  "+sText.Render("· "+kp))
			}
		}

	case catAgents:
		title = "agentes y cuentas por target/perfil"
		accs := a.store.visibleAccounts("")
		lines = append(lines, "  "+sMuted.Render(fit("AGENTE", 9)+fit("CUENTA", 15)+fit("TARGET", 11)+fit("PERFIL", 14)+"ESTADO"), "  "+fg(cBorder).Render(strings.Repeat("─", max(0, iw-4))))
		for i, accIdx := range accs {
			acc := a.store.accounts[accIdx]
			sel := i == st.catCur[catAgents]
			stText, stSt := "○ guardada", sMuted
			if acc.active {
				stText, stSt = "● activa", sOK
			}
			lines = append(lines, rowLine(iw, sel, focused && !st.catRailLock, cBrand,
				S(fit(acc.agent, 9), sBold),
				S(fit(acc.name, 15), sText),
				S(fit(acc.target, 11), targetNameStyle(a.store, acc.target)),
				S(fit(acc.identity, 14), sSub),
				S(stText, stSt),
			))
		}

	case catProfile:
		title = "perfil global · profile/config.toml"
		pr := a.store.profile
		lines = append(lines,
			"",
			"  "+sSub.Render("lockfile  ")+sOK.Render(pr.lockStatus),
			"  "+sSub.Render("dotfiles  ")+sText.Render(fmt.Sprintf("%d archivos gestionados", pr.dotfiles)),
			"",
			section("herramientas personales (mise)", "", iw),
			"  "+sText.Render(strings.Join(pr.tools, "  ·  ")),
			"",
			section("carpetas persistentes ([persist])", "", iw),
		)
		for _, pdir := range pr.persist {
			lines = append(lines, "  "+sSub.Render("· "+pdir))
		}
		lines = append(lines, "", "  "+keyCap("⏎", cOK)+" "+sSub.Render("ejecutar yoby profile lock"))
	}

	mainBox := box(title, "n crear · e editar · d borrar", lines, mainW, bodyH, mainBC, cText)
	return lipgloss.JoinHorizontal(lipgloss.Top, railBox, mainBox)
}

func (a *app) bottomBarC() string {
	st := &a.c
	if st.searching {
		return keyBar(a.w, "BUSCAR", cInfo, [][2]string{{"⏎", "fijar"}, {"Esc", "limpiar"}}, a.flash, a.flashDanger)
	}
	if !st.catalogMode {
		hints := [][2]string{{"⏎", "abrir/enfocar"}, {"Space", "paleta"}, {"Tab", "catálogo"}, {"g", "agrupar"}, {"p/t/f", "filtrar"}, {"/", "buscar"}, {"s", "apagar"}, {"d", "borrar"}, {"?", "ayuda"}}
		return keyBar(a.w, "OPERAR", cBrand, hints, a.flash, a.flashDanger)
	}
	hints := [][2]string{{"Tab", "operar"}, {"1-5", "sección"}, {"n", "crear"}, {"e", "editar"}, {"d", "borrar"}, {"⏎", "aplicar"}, {"Space", "paleta"}, {"?", "ayuda"}}
	return keyBar(a.w, "CATÁLOGO", cOK, hints, a.flash, a.flashDanger)
}
