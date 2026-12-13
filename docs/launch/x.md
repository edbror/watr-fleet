# X: Fleet

Día 5 de 12 Days of Winter. Público: gente que corre varios agentes de código en terminal. Idioma: inglés, igual que Show HN y Reddit.

Hechos verificados el 2026-12-13 contra `origin/main` y GitHub: release v0.10.9 (27-nov), repo público, `brew install edbror/tap/watr-fleet`, `fleet report` y el historial SQLite de 90 días ya están en main, telemetría real de Claude Code, Grok Build y OpenCode.

Cada post cabe en 280 caracteres. La liga va solo en el último, porque X cobra más por post con URL.

## Hilo (5 posts)

```
I run three or four AI coding agents at once, and for months the expensive part was one of them sitting on a y/n prompt for four minutes while I watched another pane. So I built Fleet, a terminal dashboard that tells me which agent is waiting on me.
```

```
Every blocked session lands in one queue, longest wait first, and I answer y or n from the dashboard without switching panes. Claude Code, Codex, Gemini, OpenCode, Grok, Aider and about twenty other CLIs get picked up from tmux by walking the process tree.
```

```
It also shows what the fleet costs: tokens, dollars, burn rate and context pressure per session. Real numbers come from Claude Code transcripts, Grok Build session files and OpenCode's local server. The other CLIs report presence and activity for now.
```

```
fleet report prints today's cost per project and per agent, plus the hours each one spent blocked versus working. It reads a local SQLite history that keeps 90 days, and nothing leaves your machine.
```

```
Go on the Charm stack, MIT, one binary, v0.10.9, pre-release. Detection is what I trust least, every agent says "I'm blocked" its own way. If Fleet misreads yours, open an issue with the prompt text.

brew install edbror/tap/watr-fleet && fleet --demo
github.com/edbror/watr-fleet
```

## Post único (si no quieres hilo)

```
Fleet is a terminal dashboard for anyone running several AI coding agents at once: one queue of the sessions waiting on you, y/n answers from that queue, and what each agent costs. Go, MIT, one binary.

brew install edbror/tap/watr-fleet && fleet --demo
github.com/edbror/watr-fleet
```

## Post único en español

```
Hice Fleet, un dashboard de terminal para quien corre varios agentes de IA a la vez: una sola cola con los que te están esperando, contestas y/n ahí, y ves cuánto cuesta cada uno. Go, MIT, un binario.

brew install edbror/tap/watr-fleet && fleet --demo
github.com/edbror/watr-fleet
```

## Media

Adjunta `docs/list.png` al primer post (la cola NEEDS YOU con una sesión bloqueada hace 4 minutos) y `docs/opensea.gif` al tercero.
