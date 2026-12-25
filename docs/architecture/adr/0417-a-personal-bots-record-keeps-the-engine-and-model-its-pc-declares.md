# ADR 0417: A personal bot's record keeps the engine and model its PC declares

> Status: accepted
> Date: 2026-12-24

## Context

[garam ADR-0416](https://github.com/garamsh/garam/blob/dec0fc987340cf8763acc47bf3cd5d71775b17fa/docs/architecture/adr/0416-a-personal-bots-record-holds-the-engine-and-model-its-pc-says-it-runs-on-shown-to-its-owner-and-deciding-nothing.md)
has a personal bot's declaration carry `ai`, the engine the bot runs on
and the model, so that its owner reads on the web what runs on a PC the
web cannot reach. The record kept neither.

## Decision

1. **`personal_bots.ai_engine` and `ai_model` hold it**, null where the
   last declaration carried none; a model is kept only beside an engine.
   Every declaration writes both, one that takes or finds a record of a
   PC too.
2. **A declaration that names nothing is refused** with 400
   (`request.invalid_argument`) and changes nothing: an `ai` with no
   engine, an empty engine or model, an engine over 64 characters, a
   model over 128, or a control character in either.
3. **Nothing is decided by it.** It is answered on the record as it was
   sent. An engine this server does not know is kept too, so a new
   harness needs no change here.

## Consequences

A bot whose PC has not declared again since answers no `ai`, and a
reader says nothing of its model. A server of before reads no `ai` in a
declaration and keeps none.
