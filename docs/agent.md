# Agent (actions)

Actions are notes with a command for your own server, e.g. "restart container 137", "install updates" or "how full are the disks?". An agent on that server carries them out with [Claude Code](https://claude.com/claude-code) and reports every step back to the note.

- **Recognised automatically**: the decision model (if set up) or the evaluation spots a command in a dictation and sends it straight to the agent.
- **Approvals**: read-only steps run right away – commands the built-in rules don't know are checked by the decision model (if set up; read-only only from 90 % confidence). Restarts, updates, changes and anything unknown wait for **Approve** or **Deny** in the note (push channel "Agent"). Without an answer the step is denied after the waiting time.
- **Result on top** of the note, the execution log collapsed below the text. Logs are deleted after 7 days; the result stays.
- Every user can pair their own agent. It only acts on the machine it runs on.

## Set up

1. On the server that should run the commands: install Claude Code and sign in once (`claude`).
2. In the web app: **User → Agent → Pair agent**. The page shows a 6-digit code and the command.
3. Run the command on the server:

   ```sh
   curl -fsSL https://raw.githubusercontent.com/dirdante2/pebble-webhook/main/install.sh | sudo bash -s -- --agent https://your.address 123456
   ```

   It installs the signed program (or uses the server's own if pebble-webhook runs there), pairs the agent and starts `pebble-agent.service` as the account that called `sudo` (`--agent-user NAME` for another one).

Program already installed: `pebble-webhook agent koppeln https://your.address 123456`, then `sudo systemctl restart pebble-agent`.

## Settings

In the web app (**User → Agent → Settings**): environment notes for the agent (where it runs, which servers exist), time limit, waiting time for approvals, cost limit and commands that may run without approval (one command start per line).

On the server, `~/.config/pebble-agent/env` holds the address and token, plus optionally:

| Variable | Meaning |
|---|---|
| `PEBBLE_AGENT_MCP` | MCP configuration (JSON, like `claude --mcp-config`), e.g. `~/.config/pebble-agent/mcp.json` – picked up automatically when it exists at pairing |
| `PEBBLE_AGENT_KONTEXT` | extra environment notes (added to the ones from the web app) |
| `PEBBLE_AGENT_MODELL` | model for claude |
| `PEBBLE_AGENT_HOOK_PORT` | local port of the approval hook (default 8791) |
| `PEBBLE_AGENT_SITZUNG` | `eigen` (default) or `voll`: like a normal `claude` session of the account – all its MCP servers, CLAUDE.md, hooks and skills |

By default the agent runs claude with its own settings only (`--setting-sources local`): hooks and permissions of your normal Claude Code sessions do not apply. With `voll` they do; approvals in the note still apply. Every action shows its session id in the log – continue it on the server with `claude --resume <id>` from `PEBBLE_AGENT_DIR` (set it to the folder you usually work in).

Logs: `journalctl -u pebble-agent -f`. Remove: **User → Agent → Remove agent**, then `sudo systemctl disable --now pebble-agent`.

## Security

The agent has shell access to its machine as its account. Only commands recognised as read-only run without approval; everything else needs your tap in the note. The token only allows the agent's own routes (task stream, reports); a new pairing replaces it.
