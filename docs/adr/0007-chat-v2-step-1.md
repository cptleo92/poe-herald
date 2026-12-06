# 0007. Chat v2 step 1: wiki format, model provider, and follow-ups

- Status: Accepted
- Date: 2026-12-05

## Context

[ADR 0006](0006-chat-v2-architecture.md) set the design of the second `/chat`: a tool loop, with the wiki as the first source. It left three questions for the start of step 1 ("a thin `/chat`: the tool loop plus wiki search and read"). This record answers them. The work itself is split into issues [#14](https://github.com/cptleo92/poe-herald/issues/14) to [#19](https://github.com/cptleo92/poe-herald/issues/19).

**What does the local wiki copy hold?** The project already had a mirror of the PoE1 wiki, about 11,000 pages downloaded as MediaWiki plain-text extracts. A check of that mirror against the question set showed that it could not support step 1. Extracts drop every table, infobox, and template result, and on this wiki that is where the numbers are:

- The Determination page had an empty "Gem level progression" section.
- The Mageblood page had none of the item's modifiers.
- The Endurance charge page had the values for monsters and not the values for players.

One group of the question set asks for exact numbers. With this mirror, the chat would have had nothing to read them from.

**Which model and provider run the loop?** The loop needs a model that calls tools reliably. The owner set a limit of $5 a month for their own use, to be looked at again if the bot gets real users. An estimate of one question is four model calls with about 30,000 input tokens in total. At that size, $5 buys about 600 to 1,200 questions on a model that costs $0.10 to $0.20 for a million input tokens, about 60 to 120 questions at $1 to $2, and about 30 at $4. So the price class of the model decides whether the bot is usable, and quality against cost has to be measured, not guessed.

There was also a problem with how to choose. The first recommendation was a specific vendor and its strongest model. It came from an AI coding assistant made by that same vendor. The owner did not want to pick a provider on that opinion, and the assistant agreed that its information on the other vendors was weaker than its information on its own.

**One question, or a conversation?** The step 1 check is about single mechanics questions. Step 2 needs a conversation in any case, because it keeps a build loaded for a thread.

## Decision

**1. The mirror stores rendered HTML, and Go code converts it to text.** The download asks the wiki for the rendered page (`action=parse&prop=text`) and saves it unchanged. A converter turns it into sections of text: it keeps paragraphs, lists, infobox text, and tables (one line for each row), and it drops hover cards, images, and navigation. The search and read tools work on sections, because one page can be very large: the Endurance charge page is about 165,000 characters of text.

**2. The model is reached through OpenRouter, and the eval picks the model.** OpenRouter is one API, in the OpenAI request format, for models from many vendors. The bot has one adapter, and the model name is an environment variable (`CHAT_MODEL`). The eval in [#17](https://github.com/cptleo92/poe-herald/issues/17) runs the question set on a cheap model and on a more expensive one, the owner grades the answers, and the result picks the default. OpenRouter credit is prepaid, so the monthly limit is a hard limit and not an alert.

The loop talks to the model through a small Go interface. The unit tests need it for a fake model, and it is also the place where a direct provider adapter can be added later.

**3. Follow-up questions are part of step 1, in a Discord thread.** The `/chat` answer opens a thread. A later message in the thread is a follow-up, and the bot reads the earlier turns back from Discord. There is no database table for conversations. This is its own issue ([#19](https://github.com/cptleo92/poe-herald/issues/19)) after the plain `/chat` command, so it does not hold up the eval.

**4. Smaller decisions.**

- A PoE2 question is handled by a rule in the system prompt: the wiki tools cover PoE1 only, and a PoE2 answer comes from general knowledge with a "not verified" label. There is no `game` option on the command.
- `/chat` does not require a linked GGG account. Wiki questions need no character.
- There is no rate limit for each user in step 1. The prepaid credit is the limit.
- The question set is committed to the repository. The answer sheets are not.

## Alternatives considered

**Wiki format**

- **Raw wikitext.** Small, with clean section marks. Rejected because the values are not in it. The Mageblood source lists modifier IDs such as `DexterityUnique__22`, and the Endurance charge source has a database query where the rendered page shows the values.
- **The wiki's Cargo database.** The wiki keeps items, gems, and modifiers in structured tables that can be queried. This is the most exact source, and it is what a larger project would use for numbers: structured data from the structured source. Rejected for step 1 because it is a second ingest pipeline with its own schema, and step 1 is meant to be good, not perfect. It can be added later behind the same search tool.
- **Keep the plain-text extracts.** No work. Rejected because the numbers stay missing.

**Model provider**

- **One provider, called directly** (Anthropic, Google, OpenAI). One official SDK and no company in the middle. Rejected for now because a comparison across vendors would need a second adapter, so the first model would be chosen on opinion. That was the exact problem the owner raised.
- **Cohere, called directly.** The project already has a Cohere key for embeddings, and the first `/chat` used a Cohere model. This was a serious candidate: its cheap models fit the budget, and the poor answers of the first version had other causes. What the existing key saves is small, an account and not code, because the first version had no tool loop. Rejected for the same reason as the other direct providers. It remains the natural second adapter.
- **Two direct adapters from the start.** A fair comparison with no company in the middle. Rejected as double the work before any result.

**Follow-ups**

- **One question, one answer, and threads only in step 2.** This was the recommendation: the step 1 check and the eval are both single-turn, so follow-ups add nothing that the check measures. The owner chose follow-ups in step 1 because that is how people ask ("and with Mageblood?"), and a chat that forgets the last message is not one that friends will use.
- **Conversations stored in the database.** The usual design for a chat product. Rejected for step 1 because Discord already stores the thread. Step 2 may need it when a build is attached to a thread.

## Consequences

- **A full download again.** The new mirror needs every page fetched once more, about 1.5 hours at the current request rate. It goes into a new directory (`data/wiki_html/`), so the old mirror and the embedding ingest continue to work.
- **A converter to maintain.** The HTML of the wiki can change. The converter has tests on fixtures cut from real pages, and a command to print one converted page for a check by eye.
- **A third company sees the prompts.** OpenRouter is between the bot and the model vendor, and it adds a fee on credit purchases. For questions about a game, this is acceptable.
- **The model is not known yet.** It is a result of [#17](https://github.com/cptleo92/poe-herald/issues/17), together with the answer to the question that ADR 0006 left open: whether full-text search is enough.
- **A privileged Discord intent.** To read follow-ups in a thread, the bot needs the Message Content intent. For a bot in fewer than 100 servers this is a toggle in the Developer Portal with no review.
- **A second entry point in the bot.** Until now all input came through slash commands and components. Follow-ups add a message handler with its own rules: which threads it answers in, and when it stops.
- **Follow-ups cost more each turn.** Each one sends the history again. The history holds only the text of questions and answers, not the tool results, and a thread has a maximum number of turns.
