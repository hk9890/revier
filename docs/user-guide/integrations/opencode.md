# opencode

revier lists opencode as an agent when it runs in an agent panel; see
[Agents](../agents.md#what-revier-sees). opencode 2.1.0 and later reports its
state to the terminal, and revier shows that state under kitty 0.50 or later
and under hc. An older opencode reports nothing, and shows `idle`.

## What you need

- `opencode` in an agent panel. Nothing to install or set.

To make it a workspace's agent, put it in the agent panel's `command` (see
[Panels](../configuration.md#panels)):

```toml
    [[target.runtime.panels]]
    kind    = "agent"
    title   = "opencode"
    command = ["opencode"]
```

## What works

- The agent list, `revier agent new`, `revier agent focus`.
- `revier agent read --screen` and `revier agent send-keys`.
- Session save and restore open the agent again, with a new conversation.

## What does not work

- `revier agent read` without `--screen`
  ([Agents](../agents.md#drive-an-agent-from-a-script)).

Before opencode 2.1.0, or under kitty before 0.50, the state is always
`idle`:

- An opencode agent never sorts first as one that needs you.
- `revier agent wait --until working` does not end.
- `revier shutdown` does not wait for an opencode turn to end, and
  `revier agent close` does not refuse an opencode agent in a turn.
