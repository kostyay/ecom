[split("\n")[] | fromjson? | select(.msg == "mcp.tool")]
| group_by([.tool, .provider])
| map({
    tool: .[0].tool,
    provider: .[0].provider,
    calls: length,
    outcomes: (group_by(.outcome) | map({key: .[0].outcome, value: length}) | from_entries),
    p95_ms: (map(.duration_ms) | sort | .[([(length * 0.95 | ceil) - 1, 0] | max)] | round)
  })
| sort_by(-.calls, .tool, .provider)
