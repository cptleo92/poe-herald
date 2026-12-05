# 0006. Chat v2: grounding, tool loop, and build order

- Status: Accepted
- Date: 2026-12-05

## Context

The first `/chat` was removed from `main` because its answers were poor (it is kept on branch `chat-v1-archive`). The goal for the second version is a chat that is more useful than a general-purpose AI assistant for Path of Exile 1: specific to the player's build, accurate, and backed by real numbers. [chat-example-threads.md](../chat-example-threads.md) shows the level of quality that is wanted. Those threads are about a player's own build: what a skill swap does to damage, and how to push a character into harder content. None of them is a question that a wiki page alone can answer.

Three questions had to be settled before any code.

**Is retrieval still needed?** Models have improved a lot since this feature was first planned, so this was tested, not assumed. 34 PoE1 questions were written in six groups: core mechanics, exact numbers, mechanics that changed in past patches, recent content, questions with a false premise, and advice. Each question was asked once to two current Claude models (Sonnet and Opus, medium effort) with no tools and no retrieval, for 68 answers. The owner read about a fifth of the answers by hand and found three recurring problems: the two models stated different facts for the same question, some answers described an old version of a mechanic, and some answers declined to give a value. The answers were not fully scored, so there is no percentage to quote, but the pattern was clear enough to decide.

**What form should retrieval take?** The project already had a classic RAG pipeline: download the wiki, split it into chunks, embed the chunks, and search them with pgvector. The failures above are mostly about exact facts, and the example threads need calculations, which no form of text retrieval can provide.

**In what order should the work be done?** The most valuable part of the feature (numbers and what-if results from Path of Building) is also the least certain part technically.

## Decision

**1. Ground the chat from the start.** The chat does not ship as a bare model with a prompt.

**2. Use a tool loop, not a single retrieve-then-answer step.** The model is given tools and decides which to call. Code runs each tool and returns the result, and the model writes the answer from those results. Each data source gets the access method that fits its shape:

| Source | Shape of the data | Access method |
|---|---|---|
| Wiki | Named pages | Search the local mirror (Postgres full-text first), then read the full page or section |
| Passive tree | Structured | Exact lookup in Postgres. Code resolves node hashes to names before the model sees a character |
| Character (GGG API), PoB export | Structured | Code fetches and parses it and removes noise. The model reads the result |
| PoB what-if | Calculation | A tool changes the build, runs the Path of Building engine, and returns the difference |
| Reference builds | Structured (PoB) | Code compares the player's build with a reference build |
| Creator transcripts (later) | Unstructured speech | Vector search. This is the one source where embeddings are the right fit |

Rules that apply to every answer. These replace an earlier goal of "100% accuracy", which could not be tested:

- Every number comes from a tool, never from the model's memory. The model does not do the arithmetic.
- Every mechanics claim names the page it came from.
- When there is no source, the bot says so.
- Advice from a build creator is presented as that creator's opinion, by name.

**3. Test the riskiest part first.** The order of work is:

0. A time-boxed feasibility test of Path of Building running headless.
1. A thin `/chat`: the tool loop plus wiki search and read. Good, not perfect.
2. Build context: a linked character or a PoB link, kept for the length of a thread.
3. Build advisor: comparison with reference builds, what-if calculations, projections.

The steps, their "done when" checks, and the open questions are kept in the [Chat v2 milestone](https://github.com/cptleo92/poe-herald/milestone/2) on GitHub, which changes as the work proceeds.

**4. Accept the build advisor on threads the system has never seen.** The example threads are used freely during development, so they cannot also be the test. When step 3 is claimed complete, the owner writes new threads about builds that are not in the examples file, runs each one once, and grades the answers. This is a held-out test. Used test threads then move into the examples file, which also holds the full procedure.

## Alternatives considered

**Retrieval**

- **No retrieval: a bare model with a good prompt, retrieval added later if needed.** This was the first recommendation, on the condition that the test above would decide. The test showed stale facts and disagreement between models, and a prompt cannot fix stale facts.
- **A web search tool from the model provider.** No ingest work at all. Rejected because it gives no control over which sources are used or how current they are, and PoE content on the open web includes a large amount of text about old patches, which is the problem being solved.

**Form of retrieval**

- **Classic vector RAG as the main method.** This is where most projects start, and the pipeline already existed. Rejected as the main path for four reasons. Exact values on this wiki live in tables and templates, which split badly into chunks. PoE questions usually name a gem, item, or keystone that has its own page, so a search by name finds it without embeddings. A question such as "does X work with Y?" needs two pages, and a single similarity search often returns neither. And the later features (character data, PoB calculations) need the model to call tools in any case, so the loop would have to be built later regardless. The existing index is kept as a possible backend for the search tool if full-text search misses too often.
- **Both from the start** (vector search to find pages, then read the full section). Likely the best quality, and the most work. Deferred until measurements show that full-text search is not enough.

**Numbers**

- **Let the model estimate damage and defence from the build's stats.** PoE damage calculation has too many interacting rules for this to be reliable, and a wrong number stated with confidence is the worst failure for this feature. Path of Building is the tool players already trust for these numbers.
- **Read only the stats stored in a PoB export.** Cheap, and kept as the fallback. It describes the build as it is, so it cannot answer "what if I change this?".

**Order**

- **Finish wiki Q&A to a high standard first.** Rejected: it would spend the most time on the part that the target threads need least, and delay learning whether the main feature is possible.

**Acceptance**

- **Use the example threads as the acceptance test.** Rejected: prompts, tools, and data would drift toward those specific builds, and a pass would say nothing about other builds.

## Consequences

- **Cost and speed per question:** an answer takes several model calls instead of one. Token use is higher and an answer may take several seconds, so `/chat` must use Discord's deferred reply. With very few users this is acceptable.
- **Model choice:** the loop needs a model that calls tools reliably. The model and provider are chosen at the start of step 1.
- **A second runtime:** Path of Building is written in Lua. Running it means another process to deploy, monitor, and size the host for. Step 0 measures this before anything depends on it.
- **If step 0 fails:** step 3 is reduced to reading the stats in a PoB export and comparing builds, with no projections.
- **Existing RAG code:** the wiki mirror (`cmd/rag download`) is reused. The chunk-and-embed ingest and the `game_knowledge` table are no longer on the main path.
- **Open questions, decided when each step starts:** the model and provider; where reference builds come from (the simplest start is that the player gives the bot the guide's PoB link); how the bot reaches the PoB engine (a process per request, one long-running process, or an existing community MCP server that already drives headless PoB).
