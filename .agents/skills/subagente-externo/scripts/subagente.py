#!/usr/bin/env python3
"""Delega una tarea en un agente externo por su CLI (Codex, OpenCode, Pi, Claude o Agy):
le pasa un prompt en una sesión nueva y trae su respuesta, con los tokens usados.

Subcomandos:
  clientes                 Los cinco clientes, si están instalados y el último elegido (JSON).
  modelos --cliente C      Comprueba la sesión de C y lista sus modelos y esfuerzos (JSON).
  lanzar --cliente C ...   Corre la tarea y devuelve la respuesta y los tokens (JSON).

El prompt queda en un archivo de la tarea, y al cliente solo se le pide que lo lea
y lo siga: así su tamaño no importa. Con --solo-lectura (para revisiones), el
prompt le prohíbe escribir fuera de su carpeta temporal; es una regla para el
agente, no un bloqueo del cliente.

Las tareas de solo lectura sobre un mismo repo corren en paralelo; una que puede
escribir lo toma en exclusiva, y si está ocupado falla en el acto con repo_ocupado.

Nunca inicia sesión en un cliente: si falta, devuelve login_requerido y el
comando que tiene que correr el usuario.

Lo último elegido se guarda en $XDG_STATE_HOME/subagente-externo (o en la carpeta
de SUBAGENTE_ESTADO, para pruebas; no cambies XDG_STATE_HOME, que los clientes
también usan).
"""

import argparse
import datetime
import fcntl
import hashlib
import json
import os
import re
import shutil
import signal
import subprocess
import sys
from pathlib import Path

ESTADO = Path(os.environ.get("SUBAGENTE_ESTADO") or Path(os.environ.get("XDG_STATE_HOME") or Path.home() / ".local/state") / "subagente-externo")
SIN_SESION = re.compile(r"not logged in|not authenticated|no stored credentials|authentication failed|no authenticated|"
                        r"unauthori[sz]ed|invalid api key|missing api key|please (log|sign) ?in", re.I)
GRACIA = 30  # segundos entre pedirle al cliente que termine y forzarlo

INDICACION = "Tus instrucciones están en el archivo {archivo}. Léelo completo y síguelo como si fuera este mensaje."
ESPACIO = """
---
Tu carpeta temporal es {espacio} (también es tu TMPDIR): úsala para archivos de trabajo, spikes o pruebas. Queda guardada con la tarea, fuera del repo.
"""
SOLO_LECTURA = """
Esta tarea es de SOLO LECTURA. No edites, crees, muevas ni borres archivos fuera de tu carpeta temporal, ni cambies el estado de git, de contenedores, de servicios o de la configuración de la máquina: otros agentes pueden estar trabajando en el mismo repo. Dentro de tu carpeta puedes escribir lo que quieras, también copias del código para probar un cambio. Corre pruebas o programas solo si escriben únicamente en tu carpeta temporal (las cachés de las herramientas no cuentan). Si para comprobar algo tendrías que hacer otra cosa, no lo hagas: dilo como algo que no pudiste verificar.

Tu resultado va completo en tu respuesta final, no en un archivo.
"""


class SinSesion(Exception):
    """Falta la sesión del cliente (o de un proveedor de Pi). El mensaje es el comando para crearla."""


class Cortado(Exception):
    """Cortaron al lanzador con una señal mientras corría el cliente."""


class Fallo(Exception):
    """El cliente no respondió como se esperaba: no es un problema de sesión."""


def salir(datos, codigo=0):
    print(json.dumps(datos, ensure_ascii=False, indent=2))
    sys.exit(codigo)


def correr(args, timeout=90):
    try:
        return subprocess.run(args, capture_output=True, text=True, timeout=timeout, stdin=subprocess.DEVNULL)
    except (OSError, subprocess.TimeoutExpired) as e:
        raise Fallo(f"no se pudo correr {' '.join(args[:3])}: {e}")


def exigir_ok(res):
    if res.returncode != 0:
        raise Fallo(f"{' '.join(res.args[:3])} terminó con código {res.returncode}: {(res.stderr or res.stdout).strip()[-500:]}")
    return res


def objeto(texto):
    try:
        r = json.loads(texto)
    except ValueError:
        return None
    return r if isinstance(r, dict) else None


def jsonl(texto):
    for linea in texto.splitlines():
        ev = objeto(linea)
        if ev is not None:
            yield ev


def resultado(**k):
    base = {"respuesta": "", "parcial": "", "tokens": None, "costo": None, "costo_nota": None, "sesion": None, "errores": []}
    base.update(k)
    return base


CORTADA = "la respuesta se cortó por el límite de longitud"


# ---------------------------------------------------------------- Codex

class Codex:
    nombre, cli, login = "Codex", "codex", "codex login"

    def sesion(self):
        res = correr(["codex", "login", "status"], 30)
        if res.returncode == 0:
            return
        if "not logged in" in (res.stdout + res.stderr).lower():
            raise SinSesion(self.login)
        exigir_ok(res)

    def modelos(self):
        datos = json.loads(exigir_ok(correr(["codex", "debug", "models"], 60)).stdout)["models"]
        return {m["slug"]: {"nombre": m.get("display_name", m["slug"]),
                            "esfuerzos": [e["effort"] for e in m.get("supported_reasoning_levels", [])]}
                for m in datos if m.get("visibility") == "list"}

    def comando(self, modelo, esfuerzo, indicacion, espacio, plazo, titulo):
        args = ["codex", "exec", "--json", "-m", modelo, "-s", "workspace-write", "--add-dir", str(espacio)]
        if esfuerzo:
            args += ["-c", f"model_reasoning_effort={esfuerzo}"]
        return args + ["--", indicacion]

    def leer(self, texto):
        t = {"entrada": 0, "cache_lectura": 0, "cache_escritura": 0, "salida": 0, "razonamiento": 0}
        turnos, mensajes, fallos, avisos, sesion = 0, [], [], [], None
        for ev in jsonl(texto):
            tipo = ev.get("type")
            if tipo == "thread.started":
                sesion = ev.get("thread_id")
            elif tipo == "item.completed" and (ev.get("item") or {}).get("type") == "agent_message":
                mensajes.append(ev["item"].get("text") or "")
            elif tipo == "turn.completed":
                turnos += 1
                u = ev.get("usage") or {}
                t["entrada"] += u.get("input_tokens") or 0
                t["cache_lectura"] += u.get("cached_input_tokens") or 0
                t["cache_escritura"] += u.get("cache_write_input_tokens") or 0
                t["salida"] += u.get("output_tokens") or 0
                t["razonamiento"] += u.get("reasoning_output_tokens") or 0
            elif tipo == "turn.failed":
                fallos.append(json.dumps(ev.get("error") or ev, ensure_ascii=False)[:500])
            elif tipo == "error":
                # Codex también avisa así cuando va a reintentar: solo cuenta si el turno no terminó.
                avisos.append(json.dumps(ev.get("message") or ev, ensure_ascii=False)[:500])
        if turnos:
            t["total"] = t["entrada"] + t["salida"]  # en Codex, la entrada ya incluye la caché
        errores = fallos or ([] if turnos else avisos)
        return resultado(respuesta=mensajes[-1].strip() if mensajes and turnos else "", parcial="\n".join(mensajes).strip(),
                         tokens=t if turnos else None, sesion=sesion, errores=errores)


# ---------------------------------------------------------------- OpenCode

class OpenCode:
    nombre, cli, login = "OpenCode", "opencode", "opencode auth login"

    def sesion(self):
        res = exigir_ok(correr(["opencode", "auth", "list", "--format", "json"], 30))
        try:
            conexiones = [c for p in json.loads(res.stdout) for c in p.get("connections", [])]
        except (ValueError, TypeError, AttributeError):
            raise Fallo(f"no se pudo leer `opencode auth list`: {res.stdout.strip()[:300]}")
        if not conexiones:
            raise SinSesion(self.login)

    def modelos(self):
        # La API del servicio de OpenCode es lo único que da los esfuerzos (variantes).
        datos = json.loads(exigir_ok(correr(["opencode", "api", "GET", "/api/model"], 60)).stdout)["data"]
        return {f'{m["providerID"]}/{m["id"]}': {"nombre": m.get("name", m["id"]), "esfuerzos": [v["id"] for v in m.get("variants", [])]}
                for m in datos if m.get("enabled", True) and m.get("status", "active") == "active"}

    def comando(self, modelo, esfuerzo, indicacion, espacio, plazo, titulo):
        return ["opencode", "run", "-m", f"{modelo}#{esfuerzo}" if esfuerzo else modelo, "--format", "json", "--title", titulo, "--", indicacion]

    def leer(self, texto):
        # La respuesta es el texto del último paso que terminó bien ("stop"): un
        # mensaje de avance antes de usar una herramienta no cuenta.
        t = {"entrada": 0, "salida": 0, "razonamiento": 0, "cache_lectura": 0, "cache_escritura": 0}
        pasos, costo, sesion, errores, buffer, final, todo = 0, None, None, [], [], "", []
        for ev in jsonl(texto):
            sesion = sesion or ev.get("sessionID")
            parte, tipo = ev.get("part") or {}, ev.get("type")
            if tipo == "text" and parte.get("text"):
                buffer.append(parte["text"])
                todo.append(parte["text"])
            elif tipo == "step_finish":
                pasos += 1
                u = parte.get("tokens") or {}
                cache = u.get("cache") or {}
                t["entrada"] += u.get("input") or 0
                t["salida"] += u.get("output") or 0
                t["razonamiento"] += u.get("reasoning") or 0
                t["cache_lectura"] += cache.get("read") or 0
                t["cache_escritura"] += cache.get("write") or 0
                if parte.get("cost") is not None:
                    costo = (costo or 0) + parte["cost"]
                motivo, paso = parte.get("reason"), "\n".join(buffer).strip()
                if motivo == "length":
                    errores.append(CORTADA)
                elif motivo not in ("tool-calls", "stop"):
                    errores.append(f"el paso terminó con motivo {motivo}")
                elif motivo == "stop" and paso:
                    final = paso
                buffer = []
            elif tipo == "error":
                errores.append(json.dumps(ev.get("error"), ensure_ascii=False)[:500])
        if pasos:
            t["total"] = sum(t.values())
        return resultado(respuesta=final, parcial="\n".join(todo).strip(), tokens=t if pasos else None, costo=costo,
                         sesion=sesion, errores=errores, costo_nota="informado por OpenCode" if costo is not None else None)


# ---------------------------------------------------------------- Pi

class Pi:
    nombre, cli, login = "Pi", "pi", "pi auth login <proveedor>"
    NIVELES = ["off", "minimal", "low", "medium", "high", "xhigh", "max"]

    def sesion(self):
        pass  # Pi tiene una sesión por proveedor: se mira en modelos().

    def modelos(self):
        res = exigir_ok(correr(["pi", "--list-models"], 60))
        out, listos = {}, {}
        for linea in res.stdout.splitlines()[1:]:
            c = linea.split()
            if len(c) < 5:
                continue
            proveedor = c[0]
            if proveedor not in listos:
                listos[proveedor] = correr(["pi", "auth", "check", "--provider", proveedor], 30).returncode == 0
            if listos[proveedor]:
                out[f"{proveedor}/{c[1]}"] = {"nombre": c[1], "esfuerzos": self.NIVELES if c[4] == "yes" else []}
        self.sin_sesion = sorted(p for p, ok in listos.items() if not ok)
        if not out:
            # Pi solo lista los modelos de proveedores con credenciales.
            raise SinSesion(f"pi auth login {self.sin_sesion[0] if self.sin_sesion else '<proveedor>'}")
        return out

    def proveedor_sin_sesion(self, modelo):
        """Si el modelo no aparece porque a su proveedor le faltan las credenciales."""
        proveedor = modelo.split("/", 1)[0] if "/" in modelo else None
        if proveedor is None:
            return None
        # {"status": "not_ready", "reason": "credentials_not_configured"} si existe y le faltan credenciales.
        estado = objeto(correr(["pi", "auth", "check", "--provider", proveedor, "--json"], 30).stdout) or {}
        return proveedor if estado.get("reason") == "credentials_not_configured" else None

    def comando(self, modelo, esfuerzo, indicacion, espacio, plazo, titulo):
        args = ["pi", "-p", "--mode", "json", "--model", modelo, "-n", titulo]
        if esfuerzo:
            args += ["--thinking", esfuerzo]
        return args + ["--", indicacion]

    def leer(self, texto):
        t = {"entrada": 0, "salida": 0, "razonamiento": 0, "cache_lectura": 0, "cache_escritura": 0, "total": 0}
        usos, costo, estimado, errores, sesion, final, todo = 0, None, False, [], None, "", []

        def sumar(u):
            nonlocal usos, costo, estimado
            usos += 1
            t["entrada"] += u.get("input") or 0
            t["salida"] += u.get("output") or 0
            t["razonamiento"] += u.get("reasoning") or 0
            t["cache_lectura"] += u.get("cacheRead") or 0
            t["cache_escritura"] += u.get("cacheWrite") or 0
            t["total"] += u.get("totalTokens") or 0
            c = u.get("cost") or {}
            if c.get("total") is not None:
                costo = (costo or 0) + c["total"]
                estimado = estimado or not c.get("totalFromProvider", False)

        for ev in jsonl(texto):
            tipo = ev.get("type")
            if tipo == "session":
                sesion = ev.get("id")
            elif tipo == "message_end" and (ev.get("message") or {}).get("role") == "assistant":
                m = ev["message"]
                sumar(m.get("usage") or {})
                texto_m = "\n".join(p.get("text", "") for p in m.get("content", []) if isinstance(p, dict) and p.get("type") == "text").strip()
                if texto_m:
                    todo.append(texto_m)
                motivo = m.get("stopReason")
                if motivo in ("error", "aborted"):
                    errores.append(m.get("errorMessage") or motivo)
                elif motivo == "length":
                    errores.append(CORTADA)
                elif motivo == "stop" and texto_m:
                    final = texto_m
            elif tipo == "compaction_end":
                # Compactar la conversación también gasta tokens, y si Pi reintenta
                # después, el error del intento anterior ya no cuenta.
                u = (ev.get("result") or {}).get("usage")
                if u:
                    sumar(u)
                if ev.get("willRetry") and not ev.get("aborted"):
                    errores = []
            elif tipo == "auto_retry_start":
                errores = []  # Pi reintenta: cuenta solo cómo termine el nuevo intento
            elif tipo == "agent_settled" and ev.get("aborted"):
                errores.append("Pi cortó la tarea")
        return resultado(respuesta=final, parcial="\n".join(todo).strip(), tokens=t if usos else None, costo=costo,
                         sesion=sesion, errores=errores,
                         costo_nota=("estimado por Pi con sus precios" if estimado else "informado por el proveedor") if costo is not None else None)


# ---------------------------------------------------------------- Claude

class Claude:
    nombre, cli, login = "Claude", "claude", "claude auth login"
    ESFUERZOS = ["low", "medium", "high", "xhigh", "max"]

    def sesion(self):
        # Sin sesión, `claude auth status` sale con código 1 pero da el JSON igual.
        res = correr(["claude", "auth", "status"], 30)
        estado = objeto(res.stdout)
        if estado is not None and not estado.get("loggedIn"):
            raise SinSesion(self.login)
        exigir_ok(res)
        if estado is None:
            raise Fallo("no se pudo leer `claude auth status`")

    def modelos(self):
        # El CLI no lista modelos: los alias apuntan al último de cada familia, y
        # también acepta el nombre completo de un modelo (claude-...).
        return {a: {"nombre": f"{a} (el último {a})", "esfuerzos": self.ESFUERZOS} for a in ("fable", "opus", "sonnet", "haiku")}

    def acepta(self, modelo):
        return modelo.startswith("claude-")

    def comando(self, modelo, esfuerzo, indicacion, espacio, plazo, titulo):
        args = ["claude", "-p", "--output-format", "json", "--model", modelo, "--permission-mode", "auto",
                "--disable-slash-commands", "--add-dir", str(espacio)]
        if esfuerzo:
            args += ["--effort", esfuerzo]
        return args + ["--", indicacion]

    def leer(self, texto):
        r = objeto(texto)
        if r is None:
            return resultado(errores=["la salida no es el JSON de --output-format json: " + texto.strip()[-300:]])
        u = r.get("usage") or {}
        t = {"entrada": u.get("input_tokens") or 0, "salida": u.get("output_tokens") or 0,
             "razonamiento": (u.get("output_tokens_details") or {}).get("thinking_tokens") or 0,
             "cache_lectura": u.get("cache_read_input_tokens") or 0, "cache_escritura": u.get("cache_creation_input_tokens") or 0}
        t["total"] = t["entrada"] + t["salida"] + t["cache_lectura"] + t["cache_escritura"]
        errores = [str(r.get("result") or r.get("subtype"))[:500]] if r.get("is_error") else []
        if r.get("stop_reason") == "max_tokens":
            errores.append(CORTADA)
        return resultado(respuesta=(r.get("result") or "").strip(), tokens=t if u else None, costo=r.get("total_cost_usd"),
                         sesion=r.get("session_id"), errores=errores,
                         costo_nota="a precio de lista, estimado por Claude" if r.get("total_cost_usd") is not None else None)


# ---------------------------------------------------------------- Agy

class Agy:
    nombre, cli, login = "Agy", "agy", "agy login"
    ESFUERZOS = ["none", "low", "medium", "high", "xhigh", "max"]
    SUFIJO = re.compile(r"^(?P<base>.+)-(?P<esfuerzo>none|low|medium|high|xhigh|max)$")

    def sesion(self):
        # `agy login --status` dice si hay sesión sin intentar iniciarla.
        if correr(["agy", "login", "--status"], 30).returncode != 0:
            raise SinSesion(self.login)

    def modelos(self):
        # Agy lleva el esfuerzo como sufijo del modelo: gemini-4-neon-low y
        # gemini-4-neon-high son el mismo modelo con dos esfuerzos.
        res = exigir_ok(correr(["agy", "models"]))
        grupos = {}
        for linea in res.stdout.splitlines():
            if "\t" not in linea:
                continue
            ident, nombre = linea.split("\t", 1)
            m = self.SUFIJO.match(ident)
            base, esfuerzo = (m["base"], m["esfuerzo"]) if m else (ident, None)
            g = grupos.setdefault(base, {"nombre": re.sub(r"\s*\([^)]*\)$", "", nombre) if m else nombre, "esfuerzos": [], "ids": {}})
            if esfuerzo:
                g["esfuerzos"].append(esfuerzo)
            g["ids"][esfuerzo] = ident
        if not grupos:
            raise Fallo("`agy models` no devolvió modelos")
        for g in grupos.values():
            g["esfuerzos"].sort(key=self.ESFUERZOS.index)
        self.ids = {(k, e): ident for k, g in grupos.items() for e, ident in g["ids"].items()}
        return grupos

    def comando(self, modelo, esfuerzo, indicacion, espacio, plazo, titulo):
        # Sin expandir comandos con barra, y con el texto pegado a --print para que
        # no se lea como opción.
        return ["agy", "--model", self.ids[(modelo, esfuerzo)], "--mode", "accept-edits", "--output-format", "json",
                "--disable-slash-commands", "--add-dir", str(espacio), f"--print-timeout={plazo}s", f"--print={indicacion}"]

    def leer(self, texto):
        r = objeto(texto)
        if r is None:
            return resultado(errores=["la salida no es el JSON de --output-format json: " + texto.strip()[-300:]])
        u = r.get("usage") or {}
        t = {"entrada": u.get("input_tokens") or 0, "salida": u.get("output_tokens") or 0,
             "razonamiento": u.get("thinking_tokens") or 0, "cache_lectura": u.get("cache_read_tokens") or 0,
             "total": u.get("total_tokens")} if u else None
        errores = [] if r.get("status") == "SUCCESS" else [f"Agy terminó con estado {r.get('status')}: {r.get('error') or ''}".strip()]
        return resultado(respuesta=(r.get("response") or "").strip(), tokens=t, sesion=r.get("conversation_id"), errores=errores)


CLIENTES = {"codex": Codex(), "opencode": OpenCode(), "pi": Pi(), "claude": Claude(), "agy": Agy()}


# ---------------------------------------------------------------- estado

def leer_estado():
    try:
        e = json.loads((ESTADO / "ultimo.json").read_text())
        return e if isinstance(e, dict) else {}
    except (OSError, ValueError):
        return {}


def guardar_estado(cliente, modelo, esfuerzo):
    ESTADO.mkdir(parents=True, exist_ok=True)
    # Un candado breve para que dos lanzamientos a la vez no se pisen la preferencia.
    with open(ESTADO / ".estado.lock", "a+") as candado:
        fcntl.flock(candado, fcntl.LOCK_EX)
        e = leer_estado()
        e["cliente"] = cliente
        e.setdefault("por_cliente", {})[cliente] = {"modelo": modelo, "esfuerzo": esfuerzo}
        tmp = ESTADO / f".ultimo.{os.getpid()}"
        tmp.write_text(json.dumps(e, ensure_ascii=False) + "\n")
        os.replace(tmp, ESTADO / "ultimo.json")


def preparar(nombre):
    """El cliente con su sesión comprobada y sus modelos, o un JSON de error."""
    c = CLIENTES[nombre]
    if not shutil.which(c.cli):
        salir({"error": f"{c.nombre} no está instalado (falta `{c.cli}` en el PATH)"}, 1)
    try:
        c.sesion()
        return c, c.modelos()
    except SinSesion as e:
        salir({"login_requerido": True, "cliente": nombre, "comando": str(e)}, 2)
    except Fallo as e:
        salir({"error": str(e)}, 1)
    except (ValueError, KeyError, TypeError, AttributeError) as e:
        salir({"error": f"no se pudo leer la lista de modelos de {c.nombre}: {e!r}"}, 1)


# ---------------------------------------------------------------- subcomandos

def cmd_clientes(_):
    previo = leer_estado().get("cliente")
    lista = [{"cliente": k, "nombre": c.nombre, "instalado": bool(shutil.which(c.cli)), "ultimo": k == previo}
             for k, c in CLIENTES.items()]
    lista.sort(key=lambda x: (not x["instalado"], not x["ultimo"]))
    salir({"ultimo": previo, "clientes": lista})


def cmd_modelos(a):
    c, modelos = preparar(a.cliente)
    previo = leer_estado().get("por_cliente", {}).get(a.cliente, {})
    esfuerzos = modelos[previo["modelo"]]["esfuerzos"] if previo.get("modelo") in modelos else \
        c.ESFUERZOS if getattr(c, "acepta", lambda _: False)(previo.get("modelo") or "") else None
    if esfuerzos is None:
        previo = {}
    elif previo.get("esfuerzo") not in esfuerzos:
        previo = {**previo, "esfuerzo": None}
    lista = [{"modelo": k, "nombre": v["nombre"], "esfuerzos": v["esfuerzos"], "ultimo": k == previo.get("modelo")}
             for k, v in modelos.items()]
    lista.sort(key=lambda m: not m["ultimo"])
    datos = {"cliente": a.cliente, "ultimo": previo, "modelos": lista}
    if getattr(c, "sin_sesion", None):
        datos["proveedores_sin_sesion"] = {p: f"pi auth login {p}" for p in c.sin_sesion}
    salir(datos)


def cmd_lanzar(a):
    if a.plazo <= 0:
        salir({"error": "--plazo tiene que ser mayor que cero"}, 1)
    try:
        texto = Path(a.prompt_file).read_text()
    except (OSError, UnicodeError) as e:
        salir({"error": f"no se pudo leer el prompt (tiene que estar en UTF-8): {e}"}, 1)
    c, modelos = preparar(a.cliente)
    esfuerzo = a.esfuerzo or None
    m = modelos.get(a.modelo)
    if m is None and getattr(c, "acepta", lambda _: False)(a.modelo):
        m = {"esfuerzos": c.ESFUERZOS}
    if m is None:
        proveedor = c.proveedor_sin_sesion(a.modelo) if isinstance(c, Pi) else None
        if proveedor:
            salir({"login_requerido": True, "cliente": a.cliente, "comando": f"pi auth login {proveedor}"}, 2)
        salir({"error": f"{c.nombre} no ofrece el modelo {a.modelo}"}, 1)
    if esfuerzo is not None and esfuerzo not in m["esfuerzos"]:
        salir({"error": f"{a.modelo} no tiene el esfuerzo {esfuerzo}", "esfuerzos": m["esfuerzos"]}, 1)
    if isinstance(c, Agy) and (a.modelo, esfuerzo) not in c.ids:
        salir({"error": f"en Agy, {a.modelo} necesita un esfuerzo", "esfuerzos": m["esfuerzos"]}, 1)

    raiz = subprocess.run(["git", "rev-parse", "--show-toplevel"], capture_output=True, text=True).stdout.strip() or os.getcwd()
    # Candado por repo: compartido para las tareas de solo lectura, exclusivo para
    # las que pueden escribir. Se suelta cuando termina este proceso, después de
    # que terminó el cliente con todos sus procesos.
    candados = ESTADO / "candados"
    candados.mkdir(parents=True, exist_ok=True)
    candado = open(candados / (hashlib.sha256(raiz.encode()).hexdigest()[:16] + ".lock"), "a+")
    try:
        fcntl.flock(candado, (fcntl.LOCK_SH if a.solo_lectura else fcntl.LOCK_EX) | fcntl.LOCK_NB)
    except BlockingIOError:
        salir({"repo_ocupado": True, "repo": raiz,
               "detalle": "hay una tarea que puede escribir en este repo" if a.solo_lectura
               else "hay otras tareas corriendo en este repo; una que puede escribir necesita el repo para ella sola"}, 3)
    guardar_estado(a.cliente, a.modelo, esfuerzo)

    titulo = re.sub(r"[^a-z0-9]+", "-", a.titulo.lower()).strip("-")[:40]
    carpeta = Path(os.environ.get("TMPDIR") or "/tmp") / "subagente-externo" / f"{datetime.datetime.now():%Y%m%d-%H%M%S}-{os.getpid()}-{a.cliente}-{titulo}"
    espacio = carpeta / "espacio"
    espacio.mkdir(parents=True)
    # El prompt va en un archivo dentro de la carpeta del agente: así su tamaño no
    # importa y el cliente recibe solo una línea.
    archivo = espacio / "PROMPT.md"
    archivo.write_text(texto.rstrip() + "\n" + ESPACIO.format(espacio=espacio) + (SOLO_LECTURA if a.solo_lectura else ""))
    indicacion = INDICACION.format(archivo=archivo)

    salida, error = carpeta / "salida.txt", carpeta / "error.log"
    inicio = datetime.datetime.now()
    rc, vencido = None, False
    # Siempre una sesión nueva: ningún comando continúa ni retoma una anterior. El
    # cliente corre en su propio grupo de procesos para poder terminarlo entero.
    with open(salida, "w") as out, open(error, "w") as err:
        try:
            proc = subprocess.Popen(c.comando(a.modelo, esfuerzo, indicacion, espacio, a.plazo, a.titulo), cwd=raiz,
                                    stdout=out, stderr=err, stdin=subprocess.DEVNULL, start_new_session=True,
                                    env={**os.environ, "TMPDIR": str(espacio)})
        except OSError as e:
            salir({"error": f"no se pudo lanzar {c.cli}: {e}", "carpeta": str(carpeta)}, 1)
        def terminar():
            # Primero se le pide que termine (OpenCode y Pi cancelan su trabajo en
            # orden); si no lo hace, se fuerza.
            try:
                os.killpg(proc.pid, signal.SIGTERM)
                proc.wait(timeout=GRACIA)
            except subprocess.TimeoutExpired:
                os.killpg(proc.pid, signal.SIGKILL)
                proc.wait()
            except ProcessLookupError:
                pass

        def cortado(senal, _):
            raise Cortado(senal)

        for senal in (signal.SIGTERM, signal.SIGHUP, signal.SIGINT):
            signal.signal(senal, cortado)
        try:
            rc = proc.wait(timeout=a.plazo)
        except subprocess.TimeoutExpired:
            vencido = True
            terminar()
        except Cortado as e:
            for senal in (signal.SIGTERM, signal.SIGHUP, signal.SIGINT):
                signal.signal(senal, signal.SIG_IGN)
            terminar()
            salir({"error": f"cortaron la tarea con la señal {signal.Signals(e.args[0]).name}", "carpeta": str(carpeta)}, 1)
        try:
            os.killpg(proc.pid, signal.SIGKILL)  # lo que el agente haya dejado corriendo
        except ProcessLookupError:
            pass
    datos = {"cliente": a.cliente, "modelo": a.modelo, "esfuerzo": esfuerzo, "solo_lectura": a.solo_lectura,
             **c.leer(salida.read_text(errors="replace"))}
    stderr = error.read_text(errors="replace")
    if vencido:
        # La salida de un cliente cortado está incompleta: el único error es el plazo.
        datos["errores"] = [f"se venció el plazo de {a.plazo} s"]
    elif rc != 0:
        datos["errores"].append(f"{c.cli} terminó con código {rc}: {stderr.strip()[-500:]}")
    if not datos["respuesta"] and not datos["errores"]:
        datos["errores"].append("el agente terminó sin respuesta final")
    datos["completa"] = not datos["errores"]
    if datos["completa"]:
        datos["parcial"] = ""
    else:
        datos["parcial"] = datos["parcial"] or datos["respuesta"]
        datos["respuesta"] = ""
    # Falta de sesión solo si la tarea falló por sí sola: un aviso en stderr no
    # invalida una respuesta completa, y un plazo vencido no es falta de sesión.
    datos["login_requerido"] = not datos["completa"] and not vencido and bool(SIN_SESION.search(" ".join(datos["errores"]) + stderr[-2000:]))
    if datos["login_requerido"]:
        datos["comando"] = c.login
    datos["segundos"] = round((datetime.datetime.now() - inicio).total_seconds(), 1)
    datos["carpeta"] = str(carpeta)
    if datos["completa"]:
        (carpeta / "respuesta.md").write_text(datos["respuesta"] + "\n")
    (carpeta / "resumen.json").write_text(json.dumps(datos, ensure_ascii=False, indent=2) + "\n")
    salir(datos, 0 if datos["completa"] else 2 if datos["login_requerido"] else 1)


def main():
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = p.add_subparsers(dest="cmd", required=True)
    sub.add_parser("clientes").set_defaults(fn=cmd_clientes)
    m = sub.add_parser("modelos")
    m.add_argument("--cliente", required=True, choices=list(CLIENTES))
    m.set_defaults(fn=cmd_modelos)
    l = sub.add_parser("lanzar")
    l.add_argument("--cliente", required=True, choices=list(CLIENTES))
    l.add_argument("--modelo", required=True, help="como lo da `modelos`")
    l.add_argument("--esfuerzo", default="", help="uno de los esfuerzos del modelo; sin él, el cliente usa el suyo por defecto")
    l.add_argument("--titulo", required=True, help="título corto de la tarea")
    l.add_argument("--prompt-file", required=True)
    l.add_argument("--solo-lectura", action="store_true", help="para revisiones: no escribe fuera de su carpeta temporal")
    l.add_argument("--plazo", type=int, default=3600, help="segundos antes de cortar la tarea (por defecto, 3600)")
    l.set_defaults(fn=cmd_lanzar)
    a = p.parse_args()
    a.fn(a)


if __name__ == "__main__":
    main()
