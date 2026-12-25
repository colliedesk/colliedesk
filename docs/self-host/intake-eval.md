# Score AI intake on your own cases

AI intake on a chat channel acts on its own only for an action its labels show it gets right (see
[What AI does by itself, per channel](../user/ai.md#when-ai-acts-on-its-own)). Before a channel has
labels of its own, an operator can score intake on cases people already decided, and record the result
so it counts towards the channel's readiness.

```sh
docker compose exec server /app/collie intake-eval \
  --workspace <workspace id> --channel <chat channel id> --scope group \
  --dataset /data/cases.jsonl [--model <another model of intake's provider>] \
  [--thresholds 0.85,0.90,0.95] [--record] [--runs 1]
```

1. It runs the same prompt and answer reader AI intake uses, with the workspace's intake provider and
   model and the channel scope's options (words to hide, patterns to mask, instructions). Each call is
   metered like any intake call, as asked by a person, and counts in the workspace's AI usage.
2. Before calling the model it prints how many cases and calls it will make. The result is JSON on
   standard output: per action (`create`, `attach`, `ignore`) the labelled cases, how many it got right
   and its severe and light errors; how labels and answers were confused; how many it would have applied
   on its own at the thresholds (the scope's unless `--thresholds` says) and how many of those were wrong;
   the calls' latency. `usage` says what the calls used: `calls`, `input_tokens`, `cache_write_tokens`,
   `cache_read_tokens`, `output_tokens`, `cache_hit_rate` (cache read ÷ all prompt tokens), `cost_usd` at
   the prices you declared for the model ([`ai.server.prices`](environment-variables.md); they count
   only when the server has its own AI provider configured, and apply even when the workspace uses its
   own key) and `provider_cost` when the provider says what a call cost (OpenRouter:
   credits). A figure nobody knows is `null`, never 0; a call that fails or reports no usage leaves the
   token counts, hit rate and costs `null`. With an OpenAI-compatible server, `cache_write_tokens` is
   always `null` (it is not reported), and `cache_read_tokens` and `cache_hit_rate` are `null` unless a
   call reported a cached token. Declare each price under the model name the provider answers with (some
   answer a dated name for an alias); under another name `cost_usd` is `null`. The same usage is printed
   as one line on standard error.
3. `--runs N` (1 to 10, 1 by default) asks every case N times in a row and marks the prompt for Claude's
   prompt cache, so the runs after the first read back what the first wrote; `runs`, the counts and the
   applied numbers then cover every answer. A cache read needs a prompt over the model's minimum (512
   tokens for the current models). A run above 1 cannot be recorded.
4. `--record` keeps the counts for the scope, the model and this server's prompt version. A newer run of
   the same dataset replaces the older one. A run keeps counting when intake moves to another model, and
   counts for nothing once the server moves to another prompt version. The same is
   `POST /api/v1/channels/{id}/ai/intake/evaluations` (an agent token's record waits for a person).

## The dataset

One case a line, already anonymised:

```json
{"place": "group",
 "before": [{"role": "staff", "sender": "Hoa", "text": "Which store?"}],
 "items": [{"role": "customer", "sender": "Lan", "text": "Store 12, the export still fails",
            "quote": {"role": "customer", "sender": "Lan", "text": "the stock export fails"}}],
 "candidates": [{"ref": "170", "reporter": "Lan", "subject": "Stock export fails", "status": "open",
                 "updated_at": "2026-10-20T03:00:00Z", "last_message": "We are looking at it"}],
 "commands": ["open"],
 "label": {"action": "attach", "target_ref": "170"}}
```

`items` are the messages to decide, `before` the ones before them in the place, `candidates` the
conversations they may join (by a reference of your own), and `label` what a person decided: `create`,
`attach` with `target_ref`, or `ignore`. A case whose label names a conversation it does not offer is left
out: AI could never get it right.

Severe errors are the ones that keep a gate closed: an `attach` of a new request (it hides it in an old
conversation) and an `ignore` of a request. Other wrong answers are light errors.
