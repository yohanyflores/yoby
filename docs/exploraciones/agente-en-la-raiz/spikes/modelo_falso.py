#!/usr/bin/env python3
"""Modelo falso para ver qué contexto arma cada agente (spike desechable).

Escucha en 127.0.0.1, guarda cada petición en <salida>/<n>.json y contesta en
el formato de la API que le hablen (Anthropic Messages, OpenAI Responses u
OpenAI Chat Completions). Si LEER tiene rutas (separadas por ':'), pide leerlas
con la herramienta del agente, una por turno, y después termina con "listo".

Uso: modelo_falso.py <puerto> <carpeta de salida> [rutas a leer]
"""
import json
import os
import sys
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

PUERTO, SALIDA = int(sys.argv[1]), sys.argv[2]
LEER = [r for r in (sys.argv[3] if len(sys.argv) > 3 else "").split(":") if r]
os.makedirs(SALIDA, exist_ok=True)
estado = {"n": 0, "leidas": 0}


def herramienta(req, ruta):
    """Elige la herramienta de lectura que ofrece el agente y sus argumentos."""
    nombres = {}
    for t in req.get("tools") or []:
        f = t.get("function") or t
        if f.get("name"):
            nombres[f["name"]] = f.get("input_schema") or f.get("parameters") or {}
    for nombre in ("Read", "read", "read_file"):
        if nombre in nombres:
            props = nombres[nombre].get("properties", {})
            clave = next((k for k in ("file_path", "filePath", "path") if k in props), "path")
            return nombre, {clave: ruta}
    for nombre in ("exec_command", "shell_command", "shell", "bash", "Bash"):
        if nombre in nombres:
            clave = "cmd" if "cmd" in nombres[nombre].get("properties", {}) else "command"
            return nombre, {clave: "cat '" + ruta + "'"}
    return None, None


class Manejador(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *a):
        pass

    def responder(self, cuerpo, tipo="application/json"):
        datos = cuerpo.encode()
        self.send_response(200)
        self.send_header("Content-Type", tipo)
        self.send_header("Content-Length", str(len(datos)))
        self.end_headers()
        self.wfile.write(datos)

    def do_HEAD(self):
        self.responder("")

    def do_GET(self):
        self.responder(json.dumps({"data": [], "models": [], "object": "list"}))

    def do_POST(self):
        crudo = self.rfile.read(int(self.headers.get("Content-Length") or 0))
        try:
            req = json.loads(crudo or b"{}")
        except ValueError:
            req = {}
        ruta = self.path.split("?")[0]
        if not ruta.endswith(("/messages", "/responses", "/chat/completions")):
            return self.responder(json.dumps({"input_tokens": 1}))
        estado["n"] += 1
        with open(f"{SALIDA}/{estado['n']:02d}.json", "w") as f:
            json.dump(req, f, ensure_ascii=False, indent=1)
        nombre = args = None
        if estado["leidas"] < len(LEER):
            nombre, args = herramienta(req, LEER[estado["leidas"]])
            if nombre:
                estado["leidas"] += 1
        getattr(self, {"messages": "anthropic", "responses": "respuestas", "completions": "chat"}[ruta.rsplit("/", 1)[1]])(req, nombre, args)

    def sse(self, eventos, con_nombre=True):
        out = []
        for e in eventos:
            if con_nombre:
                out.append(f"event: {e['type']}\n")
            out.append("data: " + (e if isinstance(e, str) else json.dumps(e)) + "\n\n")
        self.responder("".join(out), "text/event-stream")

    def anthropic(self, req, nombre, args):
        i = f"toolu_{estado['n']:04d}"
        bloque = {"type": "tool_use", "id": i, "name": nombre, "input": {}} if nombre else {"type": "text", "text": ""}
        delta = {"type": "input_json_delta", "partial_json": json.dumps(args)} if nombre else {"type": "text_delta", "text": "listo"}
        fin = "tool_use" if nombre else "end_turn"
        uso = {"input_tokens": 1, "output_tokens": 1}
        msg = {"id": f"msg_{estado['n']}", "type": "message", "role": "assistant", "model": req.get("model", "x"), "content": [], "stop_reason": None, "stop_sequence": None, "usage": uso}
        if not req.get("stream"):
            msg.update(content=[{"type": "text", "text": "listo"}], stop_reason="end_turn")
            return self.responder(json.dumps(msg))
        self.sse([
            {"type": "message_start", "message": msg},
            {"type": "content_block_start", "index": 0, "content_block": bloque},
            {"type": "content_block_delta", "index": 0, "delta": delta},
            {"type": "content_block_stop", "index": 0},
            {"type": "message_delta", "delta": {"stop_reason": fin, "stop_sequence": None}, "usage": uso},
            {"type": "message_stop"},
        ])

    def respuestas(self, req, nombre, args):
        rid = f"resp_{estado['n']}"
        if nombre:
            item = {"type": "function_call", "id": f"fc_{estado['n']}", "call_id": f"call_{estado['n']}", "name": nombre, "arguments": json.dumps(args), "status": "completed"}
        else:
            item = {"type": "message", "id": f"msg_{estado['n']}", "role": "assistant", "status": "completed", "content": [{"type": "output_text", "text": "listo", "annotations": []}]}
        uso = {"input_tokens": 1, "output_tokens": 1, "total_tokens": 2, "input_tokens_details": {"cached_tokens": 0}, "output_tokens_details": {"reasoning_tokens": 0}}
        self.sse([
            {"type": "response.created", "response": {"id": rid, "status": "in_progress", "output": []}},
            {"type": "response.output_item.added", "output_index": 0, "item": item},
            {"type": "response.output_item.done", "output_index": 0, "item": item},
            {"type": "response.completed", "response": {"id": rid, "status": "completed", "output": [item], "usage": uso}},
        ])

    def chat(self, req, nombre, args):
        delta = {"role": "assistant", "content": "listo"}
        if nombre:
            delta = {"role": "assistant", "tool_calls": [{"index": 0, "id": f"call_{estado['n']}", "type": "function", "function": {"name": nombre, "arguments": json.dumps(args)}}]}
        base = {"id": f"c{estado['n']}", "object": "chat.completion.chunk", "created": 0, "model": req.get("model", "x")}
        ev = [
            {**base, "choices": [{"index": 0, "delta": delta, "finish_reason": None}]},
            {**base, "choices": [{"index": 0, "delta": {}, "finish_reason": "tool_calls" if nombre else "stop"}], "usage": {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}},
        ]
        self.responder("".join("data: " + json.dumps(e) + "\n\n" for e in ev) + "data: [DONE]\n\n", "text/event-stream")


ThreadingHTTPServer(("127.0.0.1", PUERTO), Manejador).serve_forever()
