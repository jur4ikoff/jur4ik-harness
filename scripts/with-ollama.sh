#!/bin/sh
set -e

detach=false
if [ "${1:-}" = "--detach" ]; then
  detach=true
  shift
fi

if ! ollama list >/dev/null 2>&1; then
  if [ "$detach" = true ]; then
    mkdir -p bin
    nohup ollama serve >bin/ollama.log 2>&1 </dev/null &
  else
    ollama serve &
  fi
  ollama_pid=$!
  trap 'kill "$ollama_pid" 2>/dev/null || true; wait "$ollama_pid" 2>/dev/null || true' EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM

  for attempt in $(seq 1 30); do
    if ollama list >/dev/null 2>&1; then
      break
    fi
    if ! kill -0 "$ollama_pid" 2>/dev/null; then
      echo "Ollama failed to start" >&2
      exit 1
    fi
    sleep 1
  done
fi

if ! ollama list >/dev/null 2>&1; then
  echo "Ollama is not ready" >&2
  exit 1
fi

if ! ollama show "$LLM_MODEL" >/dev/null 2>&1; then
  ollama pull "$LLM_MODEL"
fi

"$@"

if [ "$detach" = true ] && [ -n "${ollama_pid:-}" ]; then
  trap - EXIT INT TERM
fi
