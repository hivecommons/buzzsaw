`queue run`: the GitHub rate budget is observable. The queue spends a shared
token budget (a human token, or the App installation budget with `-app-id`),
and a spent limit was its primary stall mode: `waitRateLimit` silently blocks
inside every API call for up to 15 minutes, so the queue looked idle or hung
with only `buzzsaw_queue_last_tick_success_seconds` creeping up, and an
operator could not distinguish "rate-limited until reset at T" from "forge is
down" without hand-checking the token. The adapter already parsed the budget
off every response and threw it away. The `-metrics-addr` exposition now
carries two label-free gauges, `buzzsaw_queue_forge_rate_remaining` and
`buzzsaw_queue_forge_rate_reset_seconds` (omitted until a response has
carried the rate-limit headers, so an absent series means "never observed",
not "budget spent", matching the serve convention from `buzzsaw_github_rate_*`),
and a wait longer than 30 seconds logs one line naming the wait duration and
the reset time, so a stall announces itself instead of only delaying ticks.
