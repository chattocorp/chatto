---
type: breaking
---

**Breaking:** `NewEffect` no longer takes a consumer, and `Effect.RunSource` and `EffectOptions.SourceConcurrency` are removed. Give effects to the new `NewEffectSource`, which hands the messages of one durable consumer to one or more effects of the same stream, and run `EffectSource.Run`. `EffectOptions.FilterSubjects` selects the subjects of an effect, and `Effect.FilterSubjects` returns them.
