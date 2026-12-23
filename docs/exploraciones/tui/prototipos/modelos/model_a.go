package main

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// Modelo A: estilo k9s + gh-dash.
// Pestañas por entidad arriba, tabla densa a ancho completo, drill-down con
// Enter, salto con `:` y panel inspector colapsable (`i` / Tab) con sub-tabs.

type tabA int

const (
	tabAWorkspaces tabA = iota
	tabAProjects
	tabATargets
	tabAAgents
	tabAIdentities
)

var tabANames = []string{"Workspaces", "Proyectos", "Targets", "Agentes", "Identidades"}

type stateA struct {
	tab          tabA
	cursor       [5]int
	inspector    bool
	inspTab      int
	projFilter   string
	targetFilter string
	returnTab    tabA
	hasReturn    bool
	searching    bool
	query        string
	jumping      bool
	jumpBuf      string
}

func (a *app) clampA() {
	s := &a.store
	st := &a.a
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
	lens := [5]int{
		len(s.visibleWorkspaces(st.projFilter, st.targetFilter, st.queryFor(tabAWorkspaces))),
		len(s.visibleProjects(st.queryFor(tabAProjects))),
		len(s.visibleTargets(st.queryFor(tabATargets))),
		len(s.visibleAccounts(st.queryFor(tabAAgents))),
		len(s.visibleIdentities(st.queryFor(tabAIdentities))),
	}
	for i := range lens {
		if lens[i] == 0 {
			st.cursor[i] = 0
		} else {
			st.cursor[i] = max(0, min(st.cursor[i], lens[i]-1))
		}
	}
}

func (st *stateA) queryFor(t tabA) string {
	if st.tab == t {
		return st.query
	}
	return ""
}

func (a *app) selectedWSIndexA() int {
	vis := a.store.visibleWorkspaces(a.a.projFilter, a.a.targetFilter, a.a.queryFor(tabAWorkspaces))
	if len(vis) == 0 || a.a.cursor[tabAWorkspaces] >= len(vis) {
		return -1
	}
	return vis[a.a.cursor[tabAWorkspaces]]
}

func (a *app) handleKeyA(k tea.KeyPressMsg) tea.Cmd {
	st := &a.a
	key := k.String()

	if st.jumping {
		switch key {
		case "esc":
			st.jumping, st.jumpBuf = false, ""
		case "backspace":
			if len(st.jumpBuf) > 0 {
				st.jumpBuf = st.jumpBuf[:len(st.jumpBuf)-1]
			}
		case "enter":
			cmd := strings.ToLower(strings.TrimSpace(st.jumpBuf))
			st.jumping, st.jumpBuf = false, ""
			switch {
			case strings.HasPrefix("workspaces", cmd) || cmd == "ws":
				st.tab, st.query, st.inspTab = tabAWorkspaces, "", 0
			case strings.HasPrefix("proyectos", cmd) || strings.HasPrefix("projects", cmd) || cmd == "p":
				st.tab, st.query, st.inspTab = tabAProjects, "", 0
			case strings.HasPrefix("targets", cmd) || strings.HasPrefix("servidores", cmd) || cmd == "t":
				st.tab, st.query, st.inspTab = tabATargets, "", 0
			case strings.HasPrefix("agentes", cmd) || strings.HasPrefix("agents", cmd) || strings.HasPrefix("cuentas", cmd) || cmd == "a":
				st.tab, st.query, st.inspTab = tabAAgents, "", 0
			case strings.HasPrefix("identidades", cmd) || strings.HasPrefix("identities", cmd) || cmd == "id":
				st.tab, st.query, st.inspTab = tabAIdentities, "", 0
			default:
				a.setFlash("Recurso desconocido: :"+cmd+" (usa :ws :proj :targets :agents :id)", true)
			}
		default:
			if len(k.Text) > 0 {
				st.jumpBuf += k.Text
			}
		}
		return nil
	}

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
				st.cursor[st.tab] = 0
			}
		case "down":
			st.cursor[st.tab]++
		case "up":
			st.cursor[st.tab]--
		default:
			if len(k.Text) > 0 {
				st.query += k.Text
				st.cursor[st.tab] = 0
			}
		}
		a.clampA()
		return nil
	}

	switch key {
	case "1":
		st.tab, st.query, st.inspTab, st.hasReturn = tabAWorkspaces, "", 0, false
	case "2":
		st.tab, st.query, st.inspTab, st.hasReturn = tabAProjects, "", 0, false
	case "3":
		st.tab, st.query, st.inspTab, st.hasReturn = tabATargets, "", 0, false
	case "4":
		st.tab, st.query, st.inspTab, st.hasReturn = tabAAgents, "", 0, false
	case "5":
		st.tab, st.query, st.inspTab, st.hasReturn = tabAIdentities, "", 0, false
	case "i", "tab":
		st.inspector = !st.inspector
	case "[":
		st.inspTab = max(0, st.inspTab-1)
	case "]":
		st.inspTab = min(2, st.inspTab+1)
	case "/":
		st.searching = true
	case ":":
		st.jumping, st.jumpBuf = true, ""
	case "j", "down":
		st.cursor[st.tab]++
	case "k", "up":
		st.cursor[st.tab]--
	case "esc":
		switch {
		case st.query != "":
			st.query = ""
		case st.hasReturn && st.tab == tabAWorkspaces:
			st.projFilter, st.targetFilter = "", ""
			st.tab, st.hasReturn = st.returnTab, false
		case st.projFilter != "" || st.targetFilter != "":
			st.projFilter, st.targetFilter = "", ""
		case st.inspector:
			st.inspector = false
		}
	case "n":
		switch st.tab {
		case tabAWorkspaces:
			a.form = newWorkspaceForm(&a.store, st.projFilter, st.targetFilter)
		case tabAProjects:
			a.form = newProjectForm(&a.store, "")
		case tabATargets:
			a.form = newTargetForm(&a.store, "")
		case tabAIdentities:
			a.form = newIdentityForm(&a.store, "")
		case tabAAgents:
			a.setFlash("Nueva cuenta: yoby agent account use --new (requiere login del agente)", false)
		}
	case "e":
		switch st.tab {
		case tabAProjects:
			projs := a.store.visibleProjects(st.query)
			if len(projs) > 0 {
				a.form = newProjectForm(&a.store, projs[st.cursor[tabAProjects]].id)
			}
		case tabATargets:
			tgs := a.store.visibleTargets(st.query)
			if len(tgs) > 0 {
				a.form = newTargetForm(&a.store, tgs[st.cursor[tabATargets]].id)
			}
		case tabAIdentities:
			idns := a.store.visibleIdentities(st.query)
			if len(idns) > 0 {
				a.form = newIdentityForm(&a.store, idns[st.cursor[tabAIdentities]].id)
			}
		}
	case "enter":
		switch st.tab {
		case tabAWorkspaces:
			if idx := a.selectedWSIndexA(); idx >= 0 {
				return a.startOpenWorkspace(idx, false)
			}
		case tabAProjects:
			projs := a.store.visibleProjects(st.query)
			if len(projs) > 0 {
				p := projs[st.cursor[tabAProjects]]
				if a.store.projectWSCount(p.id) == 0 {
					a.form = newWorkspaceForm(&a.store, p.id, "")
				} else {
					st.projFilter, st.targetFilter = p.id, ""
					st.returnTab, st.hasReturn = tabAProjects, true
					st.tab, st.query, st.inspTab = tabAWorkspaces, "", 0
				}
			}
		case tabATargets:
			tgs := a.store.visibleTargets(st.query)
			if len(tgs) > 0 {
				t := tgs[st.cursor[tabATargets]]
				st.targetFilter, st.projFilter = t.id, ""
				st.returnTab, st.hasReturn = tabATargets, true
				st.tab, st.query, st.inspTab = tabAWorkspaces, "", 0
			}
		case tabAAgents:
			accs := a.store.visibleAccounts(st.query)
			if len(accs) > 0 {
				accIdx := accs[st.cursor[tabAAgents]]
				if a.store.accounts[accIdx].active {
					a.setFlash(a.store.accounts[accIdx].name+" ya es la cuenta activa", false)
				} else {
					a.dlg = newSwitchAccountDialog(&a.store, accIdx)
				}
			}
		case tabAIdentities:
			idns := a.store.visibleIdentities(st.query)
			if len(idns) > 0 {
				a.form = newIdentityForm(&a.store, idns[st.cursor[tabAIdentities]].id)
			}
		}
	case "o":
		if st.tab == tabAWorkspaces {
			if idx := a.selectedWSIndexA(); idx >= 0 {
				return a.startOpenWorkspace(idx, true)
			}
		}
	case "s":
		if st.tab == tabAWorkspaces {
			if idx := a.selectedWSIndexA(); idx >= 0 {
				w := a.store.workspaces[idx]
				if w.state == wsRunning && !w.isBusy() {
					a.dlg = newStopWSDialog(w)
				}
			}
		}
	case "d":
		switch st.tab {
		case tabAWorkspaces:
			if idx := a.selectedWSIndexA(); idx >= 0 {
				a.dlg = newDeleteWSDialog(a.store.workspaces[idx])
			}
		case tabAProjects:
			projs := a.store.visibleProjects(st.query)
			if len(projs) > 0 {
				p := projs[st.cursor[tabAProjects]]
				if n := a.store.projectWSCount(p.id); n > 0 {
					a.setFlash(fmt.Sprintf("%s tiene %d workspace(s); bórralos primero", p.id, n), true)
				} else {
					a.dlg = newDeleteEntityDialog("proyecto", p.id)
				}
			}
		case tabATargets:
			tgs := a.store.visibleTargets(st.query)
			if len(tgs) > 0 {
				t := tgs[st.cursor[tabATargets]]
				if n := a.store.targetAllWSCount(t.id); n > 0 {
					a.setFlash(fmt.Sprintf("%s tiene %d workspace(s) registrados", t.id, n), true)
				} else {
					a.dlg = newDeleteEntityDialog("target", t.id)
				}
			}
		case tabAIdentities:
			idns := a.store.visibleIdentities(st.query)
			if len(idns) > 0 {
				idn := idns[st.cursor[tabAIdentities]]
				if n := a.store.identityAllProjectsCount(idn.id); n > 0 {
					a.setFlash(fmt.Sprintf("%s está en uso por %d proyecto(s)", idn.id, n), true)
				} else {
					a.dlg = newDeleteEntityDialog("identidad", idn.id)
				}
			}
		}
	case "r":
		switch st.tab {
		case tabAWorkspaces:
			if idx := a.selectedWSIndexA(); idx >= 0 {
				w := &a.store.workspaces[idx]
				if w.state == wsUnknown {
					return a.retryTarget(w.target)
				}
				w.reviewed = "ahora"
				a.setFlash("Repositorios de "+w.name+" revisados", false)
			}
		case tabATargets:
			tgs := a.store.visibleTargets(st.query)
			if len(tgs) > 0 {
				return a.retryTarget(tgs[st.cursor[tabATargets]].id)
			}
		}
	case "u":
		switch st.tab {
		case tabAWorkspaces:
			if idx := a.selectedWSIndexA(); idx >= 0 {
				a.upgradeWorkspaceExperience(idx)
			}
		case tabATargets:
			tgs := a.store.visibleTargets(st.query)
			if len(tgs) > 0 {
				a.upgradeTargetExperience(tgs[st.cursor[tabATargets]].id)
			}
		case tabAAgents:
			accs := a.store.visibleAccounts(st.query)
			if len(accs) > 0 {
				a.upgradeTargetAgents(a.store.accounts[accs[st.cursor[tabAAgents]]].target)
			}
		}
	case "l":
		if st.tab == tabAProjects {
			projs := a.store.visibleProjects(st.query)
			if len(projs) > 0 {
				a.lockProjectMise(projs[st.cursor[tabAProjects]].id)
			}
		}
	case "c":
		if st.tab == tabAWorkspaces {
			if idx := a.selectedWSIndexA(); idx >= 0 {
				w := a.store.workspaces[idx]
				for _, accIdx := range a.store.visibleAccounts("") {
					acc := a.store.accounts[accIdx]
					if acc.target == w.target && acc.identity == w.identity && !acc.active {
						a.dlg = newSwitchAccountDialog(&a.store, accIdx)
						return nil
					}
				}
				a.setFlash("No hay otra cuenta guardada para "+w.target+"/"+w.identity, false)
			}
		}
	}
	a.clampA()
	return nil
}

func (a *app) viewA() string {
	a.clampA()
	st := &a.a

	// Barra superior: marca + pestañas 1..5 + labels + alertas targets + indicador de modelo
	left := []seg{P(pill("yoby", cBrand)), S(" ", sText)}
	for i, name := range tabANames {
		num := fmt.Sprintf("%d", i+1)
		if tabA(i) == st.tab {
			left = append(left, P(chip(num+" "+name, cBrand)), S(" ", sText))
		} else if a.w >= 100 {
			left = append(left, S(" "+num+" ", sMuted), S(name+" ", sSub))
		} else {
			left = append(left, S(" "+num+":"+name[:min(3, len(name))]+" ", sSub))
		}
	}

	var right []seg
	if a.store.hasLabelFilter() {
		right = append(right, S(" f ", sMuted), P(chip("#"+strings.Join(a.store.activeLabelList(), ","), cOK)))
	} else {
		right = append(right, S(" f ", sBrand), S("todas ", sSub))
	}
	if down := a.store.unreachableVisibleTargets(); len(down) > 0 {
		right = append(right, S(" ✗ "+down[0].id+" ", sDanger))
	}
	right = append(right, S(" ", sMuted), P(chip("A · k9s", cInfo)))
	topBar := bar(a.w, left, right)

	bodyH := a.h - 2
	// Sub-barra opcional de drill-down / búsqueda / salto `:`
	subBar := ""
	if st.jumping {
		subBar = bar(a.w, []seg{
			S(" :", sBrand.Bold(true)),
			S(st.jumpBuf+"█", sBold),
			S("   recursos: ws · proj · targets · agents · id", sMuted),
		}, nil)
		bodyH--
	} else if st.projFilter != "" || st.targetFilter != "" || st.searching || st.query != "" {
		var crumbs []seg
		if st.projFilter != "" {
			crumbs = append(crumbs, S(" filtro ", sMuted), P(chip("proyecto: "+st.projFilter, cBrand)), S(" ", sText))
		}
		if st.targetFilter != "" {
			crumbs = append(crumbs, S(" filtro ", sMuted), P(chip("target: "+st.targetFilter, cInfo)), S(" ", sText))
		}
		if st.searching {
			crumbs = append(crumbs, S(" / ", sBrand.Bold(true)), S(st.query+"█", sBold))
		} else if st.query != "" {
			crumbs = append(crumbs, S(" / ", sBrand), P(chip(st.query, cText)))
		}
		subBar = bar(a.w, crumbs, []seg{S(" Esc limpiar ", sMuted)})
		bodyH--
	}

	// Cuerpo: tabla a 100% o tabla + inspector colapsable
	var body string
	if st.inspector && a.w >= 92 {
		inspW := max(42, a.w*42/100)
		tableW := a.w - inspW
		body = lipgloss.JoinHorizontal(lipgloss.Top, a.tableBoxA(tableW, bodyH), a.inspectorBoxA(inspW, bodyH))
	} else if st.inspector {
		// En 80×24 el inspector toma toda la pantalla limpiamente y Esc vuelve a la tabla.
		body = a.inspectorBoxA(a.w, bodyH)
	} else {
		body = a.tableBoxA(a.w, bodyH)
	}

	bottomBar := a.bottomBarA()
	if subBar != "" {
		return topBar + "\n" + subBar + "\n" + body + "\n" + bottomBar
	}
	return topBar + "\n" + body + "\n" + bottomBar
}

func (a *app) tableBoxA(w, h int) string {
	st := &a.a
	iw := w - 2
	focused := a.form == nil && a.dlg == nil
	border := cBrand
	if !focused {
		border = cBorder
	}

	var title, tag string
	var header string
	var rows []string

	switch st.tab {
	case tabAWorkspaces:
		vis := a.store.visibleWorkspaces(st.projFilter, st.targetFilter, st.query)
		title = "workspaces"
		tag = fmt.Sprintf("%d/%d", min(st.cursor[tabAWorkspaces]+1, len(vis)), len(vis))
		if iw >= 90 {
			header = "  " + sMuted.Render(fit("WORKSPACE", 18)+fit("PROYECTO", 13)+fit("TARGET", 11)+fit("ESTADO", 15)+fit("VENTANA", 15)+fit("EXP", 8)+"USO")
		} else {
			header = "  " + sMuted.Render(fit("WORKSPACE", 16)+fit("PROY", 10)+fit("TARGET", 10)+fit("ESTADO", 14)+"VENTANA")
		}
		for i, idx := range vis {
			ws := a.store.workspaces[idx]
			p, _ := a.store.projectByID(ws.project)
			sel := i == st.cursor[tabAWorkspaces]
			pend := S("  ", sMuted)
			if ws.hasPending() {
				pend = S("! ", sWarn.Bold(true))
			}
			expS := S(fit(ws.experience, 8), sMuted)
			if ws.expUpgrade != "" {
				expS = S(fit(ws.experience+"↑", 8), sBrand)
			}
			if iw >= 90 {
				rows = append(rows, rowLine(iw, sel, focused, projectColor(p.icon),
					S(fit(ws.name, 16), sBold), pend,
					S("■ ", fg(projectColor(p.icon))), S(fit(ws.project, 11), sText),
					S(fit(ws.target, 11), targetNameStyle(a.store, ws.target)),
					S(fit(wsStateBadge(ws).t, 15), wsStateBadge(ws).st),
					S(fit(wsWindowBadge(ws).t, 15), wsWindowBadge(ws).st),
					expS,
					S(ws.lastUsed, sSub),
				))
			} else {
				rows = append(rows, rowLine(iw, sel, focused, projectColor(p.icon),
					S(fit(ws.name, 14), sBold), pend,
					S("■ ", fg(projectColor(p.icon))), S(fit(ws.project, 8), sText),
					S(fit(ws.target, 10), targetNameStyle(a.store, ws.target)),
					S(fit(wsStateBadge(ws).t, 14), wsStateBadge(ws).st),
					wsWindowBadge(ws),
				))
			}
		}

	case tabAProjects:
		projs := a.store.visibleProjects(st.query)
		title = "proyectos"
		tag = fmt.Sprintf("%d/%d", min(st.cursor[tabAProjects]+1, len(projs)), len(projs))
		header = "  " + sMuted.Render(fit("PROYECTO", 16)+fit("LABELS", 14)+fit("WS", 5)+fit("IDENTIDADES", 18)+fit("MISE", 18)+"REPOS")
		for i, p := range projs {
			sel := i == st.cursor[tabAProjects]
			wsCount := fmt.Sprintf("%d", a.store.projectWSCount(p.id))
			wsStyle := sText
			if wsCount == "0" {
				wsCount, wsStyle = "–", sMuted
			}
			miseSt := sOK
			if p.miseStatus != "al día" {
				miseSt = sWarn
			}
			rows = append(rows, rowLine(iw, sel, focused, projectColor(p.icon),
				S("■ ", fg(projectColor(p.icon))), S(fit(p.id, 14), sBold),
				S(fit(strings.Join(p.labels, ","), 14), sSub),
				S(fit(wsCount, 5), wsStyle),
				S(fit(strings.Join(p.identities, ","), 18), sText),
				S(fit(p.miseStatus, 18), miseSt),
				S(fmt.Sprintf("%d repo(s)", len(p.repos)), sSub),
			))
		}

	case tabATargets:
		tgs := a.store.visibleTargets(st.query)
		title = "targets · máquinas"
		tag = fmt.Sprintf("%d/%d", min(st.cursor[tabATargets]+1, len(tgs)), len(tgs))
		header = "  " + sMuted.Render(fit("TARGET", 13)+fit("CONEXIÓN", 15)+fit("ESTADO", 16)+fit("WS", 8)+fit("EXP", 9)+fit("DOCKER", 10)+"AGENTES")
		for i, t := range tgs {
			sel := i == st.cursor[tabATargets]
			conn := "ssh " + t.sshAlias
			if t.isLocal {
				conn = "esta máquina"
			}
			tot, run := a.store.targetWSCounts(t.id)
			expStr, expSt := t.experience, sOK
			if t.experience != t.expLatest {
				expStr, expSt = t.experience+"→"+t.expLatest, sBrand
			}
			upAgents := 0
			for _, ag := range t.agents {
				if ag.hasUpgrade() {
					upAgents++
				}
			}
			agStr, agSt := fmt.Sprintf("%d al día", len(t.agents)), sOK
			if upAgents > 0 {
				agStr, agSt = fmt.Sprintf("%d (↑%d)", len(t.agents), upAgents), sWarn
			}
			ts := targetStateSeg(t)
			rows = append(rows, rowLine(iw, sel, focused, cInfo,
				S(fit(t.id, 13), sBold),
				S(fit(conn, 15), sSub),
				S(fit(ts.t, 16), ts.st),
				S(fit(fmt.Sprintf("%d (%d●)", tot, run), 8), sText),
				S(fit(expStr, 9), expSt),
				S(fit(t.dockerVer, 10), sMuted),
				S(agStr, agSt),
			))
		}

	case tabAAgents:
		accs := a.store.visibleAccounts(st.query)
		title = "agentes y cuentas"
		tag = fmt.Sprintf("%d/%d", min(st.cursor[tabAAgents]+1, len(accs)), len(accs))
		if iw >= 84 {
			header = "  " + sMuted.Render(fit("AGENTE", 10)+fit("CUENTA", 16)+fit("TARGET", 11)+fit("IDENTIDAD", 16)+fit("ESTADO", 12)+"WORKSPACES AFECTADOS")
		} else {
			header = "  " + sMuted.Render(fit("AGENTE", 9)+fit("CUENTA", 15)+fit("TARGET", 10)+fit("IDENTIDAD", 15)+"ESTADO")
		}
		for i, accIdx := range accs {
			acc := a.store.accounts[accIdx]
			sel := i == st.cursor[tabAAgents]
			stText, stStyle := "○ guardada", sMuted
			if acc.active {
				stText, stStyle = "● activa", sOK
			}
			aff := strings.Join(a.store.affectedWorkspaces(acc.target, acc.identity), ", ")
			if aff == "" {
				aff = "—"
			}
			if iw >= 84 {
				rows = append(rows, rowLine(iw, sel, focused, cBrand,
					S(fit(acc.agent, 10), sBold),
					S(fit(acc.name, 16), sText),
					S(fit(acc.target, 11), targetNameStyle(a.store, acc.target)),
					S(fit(acc.identity, 16), sSub),
					S(fit(stText, 12), stStyle),
					S(aff, sSub),
				))
			} else {
				rows = append(rows, rowLine(iw, sel, focused, cBrand,
					S(fit(acc.agent, 9), sBold),
					S(fit(acc.name, 15), sText),
					S(fit(acc.target, 10), targetNameStyle(a.store, acc.target)),
					S(fit(acc.identity, 15), sSub),
					S(stText, stStyle),
				))
			}
		}

	case tabAIdentities:
		idns := a.store.visibleIdentities(st.query)
		title = "identidades · perfiles SSH y Git"
		tag = fmt.Sprintf("%d/%d", min(st.cursor[tabAIdentities]+1, len(idns)), len(idns))
		header = "  " + sMuted.Render(fit("IDENTIDAD", 16)+fit("AGENTE SSH", 13)+fit("LLAVES", 8)+fit("GIT EMAIL", 24)+"PROYECTOS")
		for i, idn := range idns {
			sel := i == st.cursor[tabAIdentities]
			agSt, agText := sMuted, "○ frío"
			if idn.agentLoaded {
				agSt, agText = sOK, "● cargado"
			}
			projs := strings.Join(a.store.identityProjects(idn.id), ", ")
			if projs == "" {
				projs = "—"
			}
			rows = append(rows, rowLine(iw, sel, focused, cMauve,
				S(fit(idn.id, 16), sBold),
				S(fit(agText, 13), agSt),
				S(fit(fmt.Sprintf("%d", len(idn.keys)), 8), sText),
				S(fit(idn.gitEmail, 24), sSub),
				S(projs, sSub),
			))
		}
	}

	body := []string{header, "  " + fg(cBorder).Render(strings.Repeat("─", max(0, iw-4)))}
	if len(rows) == 0 {
		body = append(body, "", "  "+sMuted.Render("Sin elementos en esta vista. Pulsa n para crear o Esc para limpiar filtros."))
	} else {
		body = append(body, scrollWindow(rows, st.cursor[st.tab], h-4)...)
	}
	return box(title, tag, body, w, h, border, cText)
}

func (a *app) inspectorBoxA(w, h int) string {
	st := &a.a
	iw := w - 2
	var lines []string
	var title string
	border := cInfo

	switch st.tab {
	case tabAWorkspaces:
		idx := a.selectedWSIndexA()
		if idx < 0 {
			return box("inspector", "", []string{"", "  " + sMuted.Render("Sin workspace seleccionado.")}, w, h, cBorder, cSub)
		}
		ws := a.store.workspaces[idx]
		p, _ := a.store.projectByID(ws.project)
		border = projectColor(p.icon)
		title = "inspector · " + ws.name
		tabs := []string{"Resumen", "Repos", "Experiencia"}
		lines = append(lines, renderSubTabs(tabs, st.inspTab, iw), "")
		switch st.inspTab {
		case 0:
			wsBadge := wsStateBadge(ws)
			winBadge := wsWindowBadge(ws)
			meta := []string{
				fg(border).Bold(true).Render(ws.name),
				wsBadge.st.Render(wsBadge.t) + "  " + winBadge.st.Render(winBadge.t),
				sSub.Render("proyecto ") + sText.Render(ws.project) + sSub.Render(" · target ") + sText.Render(ws.target),
				sSub.Render("identidad ") + sText.Render(ws.identity) + sSub.Render(" · rama ") + sText.Render(ws.branch),
			}
			lines = append(lines, headerWithIcon(p.icon, a.gfx, meta, iw)...)
			if ws.windows > 0 {
				lines = append(lines, "", "  "+sInfo.Render("▣ Ventana activa: su panel TUI gestiona forwards, inbox y tareas."))
			}
			lines = append(lines, renderWSAccountsDetail(&a.store, ws, iw)...)
		case 1:
			lines = append(lines, renderWSReposDetail(ws, iw)...)
		case 2:
			lines = append(lines, renderWSExperienceDetail(ws, iw)...)
		}

	case tabAProjects:
		projs := a.store.visibleProjects(st.query)
		if len(projs) == 0 {
			return box("inspector", "", []string{"", "  " + sMuted.Render("Sin proyecto seleccionado.")}, w, h, cBorder, cSub)
		}
		p := projs[st.cursor[tabAProjects]]
		border = projectColor(p.icon)
		title = "proyecto · " + p.id
		tabs := []string{"Resumen", "Repos y Mise", "Workspaces"}
		lines = append(lines, renderSubTabs(tabs, st.inspTab, iw), "")
		switch st.inspTab {
		case 0:
			meta := []string{
				fg(border).Bold(true).Render(p.id),
				sSub.Render("labels ") + sText.Render(orDash(strings.Join(p.labels, ", "))),
				sSub.Render("identidades ") + sText.Render(strings.Join(p.identities, ", ")),
				sSub.Render("ícono ") + sMuted.Render(projectIconName(p.icon)),
			}
			lines = append(lines, headerWithIcon(p.icon, a.gfx, meta, iw)...)
			lines = append(lines, "", "  "+keyCap("⏎", cBrand)+" "+sSub.Render("ver sus workspaces")+"  "+keyCap("e", cInfo)+" "+sSub.Render("editar"))
		case 1:
			lines = append(lines, section("repositorios", "", iw), "")
			for i, r := range p.repos {
				tag := ""
				if i == 0 {
					tag = " " + sBrand.Render("principal")
				}
				lines = append(lines, "  "+sText.Render(tail(r, max(12, iw-16)))+tag)
			}
			lines = append(lines, "", section("capa de mise", p.miseStatus, iw), "")
			for _, tool := range p.miseTools {
				lines = append(lines, "  "+sSub.Render("· "+tool))
			}
			lines = append(lines, "", "  "+keyCap("l", cBrand)+" "+sSub.Render("yoby project lock "+p.id))
		case 2:
			lines = append(lines, section("workspaces del proyecto", "", iw), "")
			found := false
			for _, w := range a.store.workspaces {
				if w.project == p.id {
					found = true
					lines = append(lines, "  "+wsStateDot(w).st.Render(wsStateDot(w).t)+" "+sBold.Render(fit(w.name, 16))+sSub.Render(fit(w.target, 11))+wsWindowBadge(w).st.Render(wsWindowBadge(w).t))
				}
			}
			if !found {
				lines = append(lines, "  "+sMuted.Render("Todavía no tiene workspaces. Pulsa Enter para crear el primero."))
			}
		}

	case tabATargets:
		tgs := a.store.visibleTargets(st.query)
		if len(tgs) == 0 {
			return box("inspector", "", []string{"", "  " + sMuted.Render("Sin target seleccionado.")}, w, h, cBorder, cSub)
		}
		t := tgs[st.cursor[tabATargets]]
		title = "target · " + t.id
		tabs := []string{"Salud", "Agentes", "Experiencia"}
		lines = append(lines, renderSubTabs(tabs, st.inspTab, iw), "")
		switch st.inspTab {
		case 0:
			ts := targetStateSeg(t)
			lines = append(lines,
				"  "+sBold.Render(t.id)+"  "+ts.st.Render(ts.t),
				"  "+sSub.Render("raíz   ")+sText.Render(t.root),
				"  "+sSub.Render("docker ")+sText.Render(t.dockerVer),
			)
			if t.errDetail != "" {
				lines = append(lines, "", "  "+sDanger.Render("✗ "+t.errDetail), "  "+keyCap("r", cBrand)+" "+sSub.Render("reintentar conexión SSH"))
			} else {
				lines = append(lines, "", "  "+keyCap("⏎", cBrand)+" "+sSub.Render("ver workspaces de "+t.id)+"  "+keyCap("e", cInfo)+" "+sSub.Render("editar"))
			}
		case 1:
			lines = append(lines, section("agentes instalados", t.id, iw), "")
			for _, ag := range t.agents {
				badge := sOK.Render("✓ al día")
				if ag.hasUpgrade() {
					badge = sBrand.Render("↑ " + ag.latest)
				}
				lines = append(lines, "  "+sBold.Render(fit(ag.name, 10))+sText.Render(fit(ag.version, 10))+badge)
			}
			lines = append(lines, "", "  "+sMuted.Render("Se montan en solo lectura en todos los workspaces del target."))
		case 2:
			lines = append(lines, section("experiencia en el target", "", iw), "")
			lines = append(lines, "  "+sSub.Render("actual     ")+sBold.Render("experience-"+t.experience))
			lines = append(lines, "  "+sSub.Render("disponible ")+sBrand.Render("experience-"+t.expLatest))
			if t.experience != t.expLatest {
				lines = append(lines, "", "  "+keyCap("u", cBrand)+" "+sSub.Render("actualizar experiencia del target"))
			}
		}

	case tabAAgents:
		accs := a.store.visibleAccounts(st.query)
		if len(accs) == 0 {
			return box("inspector", "", []string{"", "  " + sMuted.Render("Sin cuenta seleccionada.")}, w, h, cBorder, cSub)
		}
		acc := a.store.accounts[accs[st.cursor[tabAAgents]]]
		title = "cuenta · " + acc.name
		lines = append(lines,
			"",
			"  "+sBold.Render(acc.agent+" · "+acc.name),
			"  "+sSub.Render("target    ")+sText.Render(acc.target),
			"  "+sSub.Render("identidad ")+sText.Render(acc.identity),
			"  "+sSub.Render("uso       ")+sText.Render(acc.lastUsed),
			"",
			section("alcance compartido", "ADR-0036", iw),
			"",
		)
		aff := a.store.affectedWorkspaces(acc.target, acc.identity)
		if len(aff) == 0 {
			lines = append(lines, "  "+sMuted.Render("Ningún workspace visible usa este perfil en "+acc.target+"."))
		} else {
			lines = append(lines, "  "+sSub.Render("Workspaces que comparten esta credencial:"))
			for _, name := range aff {
				lines = append(lines, "    "+sText.Render("· "+name))
			}
		}
		if !acc.active {
			lines = append(lines, "", "  "+keyCap("⏎", cOK)+" "+sText.Render("activar esta cuenta"))
		}

	case tabAIdentities:
		idns := a.store.visibleIdentities(st.query)
		if len(idns) == 0 {
			return box("inspector", "", []string{"", "  " + sMuted.Render("Sin identidad seleccionada.")}, w, h, cBorder, cSub)
		}
		idn := idns[st.cursor[tabAIdentities]]
		title = "identidad · " + idn.id
		lines = append(lines,
			"",
			"  "+sBold.Render(idn.id),
			"  "+sSub.Render("git.name  ")+sText.Render(orDash(idn.gitName)),
			"  "+sSub.Render("git.email ")+sText.Render(orDash(idn.gitEmail)),
			"",
			section("llaves SSH en este host", "", iw),
			"",
		)
		for _, kpath := range idn.keys {
			lines = append(lines, "  "+sText.Render("· "+kpath))
		}
		lines = append(lines, "", section("proyectos permitidos", "", iw), "")
		for _, pid := range a.store.identityProjects(idn.id) {
			lines = append(lines, "  "+sSub.Render("· "+pid))
		}
		lines = append(lines, "", "  "+keyCap("e", cInfo)+" "+sSub.Render("editar llaves e identidad Git"))
	}

	return box(title, "[ ] pestaña · i ocultar", lines, w, h, border, border)
}

func (a *app) bottomBarA() string {
	st := &a.a
	if st.searching {
		return keyBar(a.w, "BUSCAR", cInfo, [][2]string{{"⏎", "fijar"}, {"↑↓", "mover"}, {"Esc", "limpiar"}}, a.flash, a.flashDanger)
	}
	if st.jumping {
		return keyBar(a.w, "IR A", cBrand, [][2]string{{"⏎", "saltar"}, {"Esc", "cancelar"}}, a.flash, a.flashDanger)
	}
	var hints [][2]string
	switch st.tab {
	case tabAWorkspaces:
		if idx := a.selectedWSIndexA(); idx >= 0 {
			ws := a.store.workspaces[idx]
			if ws.windows > 0 {
				hints = append(hints, [2]string{"⏎", "ir a ventana"})
			} else if ws.state == wsStopped {
				hints = append(hints, [2]string{"⏎", "arrancar y abrir"})
			} else if ws.state == wsUnknown {
				hints = append(hints, [2]string{"r", "reintentar"})
			} else {
				hints = append(hints, [2]string{"⏎", "abrir ventana"})
			}
		}
		hints = append(hints, [2]string{"i", "inspector"}, [2]string{"s", "apagar"}, [2]string{"d", "borrar"}, [2]string{"n", "nuevo"}, [2]string{"/", "buscar"}, [2]string{":", "recurso"}, [2]string{"?", "ayuda"})
	case tabAProjects:
		hints = [][2]string{{"⏎", "workspaces"}, {"n", "nuevo"}, {"e", "editar"}, {"l", "lock mise"}, {"d", "borrar"}, {"i", "inspector"}, {"/", "buscar"}, {"?", "ayuda"}}
	case tabATargets:
		hints = [][2]string{{"⏎", "workspaces"}, {"n", "nuevo"}, {"e", "editar"}, {"r", "probar"}, {"u", "upgrade exp"}, {"i", "inspector"}, {"?", "ayuda"}}
	case tabAAgents:
		hints = [][2]string{{"⏎", "activar cuenta"}, {"u", "actualizar agentes"}, {"i", "inspector"}, {"/", "buscar"}, {"?", "ayuda"}}
	case tabAIdentities:
		hints = [][2]string{{"n", "nueva"}, {"e", "editar"}, {"d", "borrar"}, {"i", "inspector"}, {"/", "buscar"}, {"?", "ayuda"}}
	}
	return keyBar(a.w, "NORMAL", cBrand, hints, a.flash, a.flashDanger)
}

func renderSubTabs(names []string, active int, iw int) string {
	var parts []string
	for i, n := range names {
		if i == active {
			parts = append(parts, chip(n, cBrand))
		} else {
			parts = append(parts, sMuted.Render(" "+n+" "))
		}
	}
	return "  " + fit(strings.Join(parts, " "), max(0, iw-4))
}

func targetNameStyle(s store, id string) lipgloss.Style {
	if t, ok := s.targetByID(id); ok && t.state == tgUnreachable {
		return sDanger
	}
	return sSub
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}
