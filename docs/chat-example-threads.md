# Chat example threads

These threads show the level of quality the chat should reach: how specific, how accurate, and how helpful an answer should be. Add new threads at the bottom at any time.

## How to read this file

**These are illustrations, not targets.**

- They are not acceptance tests and they are not the scope of the feature. The chat must handle builds, skills, creators, and questions that do not appear here.
- The threads are contrived. The bot answers in them are guesses written by a player, so the facts and numbers in them can be wrong. Do not use them as a source of game knowledge.
- Do not tune prompts, tools, data, or tests to these specific builds, creators, or numbers. A change that makes these threads work and nothing else is not progress.
- Take the qualities from them, listed below. Leave the content.

## Qualities the threads show

1. **It knows the build.** The bot works from the player's real character or PoB, and it recognises the guide or creator the build comes from.
2. **Numbers are real.** Current numbers come from a calculation on the player's build, not from memory.
3. **Projections are honest.** A forecast is a range, and the bot states what it assumed.
4. **It explains why.** A suggestion comes with the mechanic behind it.
5. **Advice is grounded.** Suggestions come from real reference builds and their progression, and the bot names them.
6. **It follows the conversation.** A second question builds on the first with the build still loaded.
7. **It gives next steps.** Both the large upgrade and the smaller steps a player can take now.

## How the feature is tested: the held-out test

The threads in this file are used freely to build and tune the chat, so they cannot also be the test. A system tuned to them would pass and still fail on other builds. The build advisor is accepted on threads it has never seen:

1. Development uses this file. No one writes test threads yet.
2. When the build advisor is claimed complete, the owner writes 3 to 5 new threads. They use builds that are not in this file, for example a friend's character.
3. Each thread is run once, with no changes to the bot between runs.
4. The owner grades each answer on the qualities above and compares the numbers with the Path of Building desktop app.
5. If most threads pass, the build advisor is complete. If not, the fix must be general, and the next test uses new threads.

After a test, the used threads move into this file. They have been seen, so they cannot be test threads again.

**For anyone working on the chat, including AI agents:** do not ask for the test threads in advance.

## Threads

Format: `Me` is the player, `Bot` is the chat. Text in brackets describes the content of an answer where the exact words do not matter.

### 1. Skill swap on a Static Strike Guardian

**Me:** See my Static Strike Guardian. The build creator suggests switching to SSGOL. Clear will be better, but I'll lose some single-target. How hard is the swap, and what will my numbers look like after?

**Bot:** You're referring to alohaa's build. To switch to SSGOL, you need more attack speed [explains why]. Your current DPS is 13M and it'll drop to roughly 9-11M if you swap just the core pieces and find a quarterstaff with the same PDPS but higher attack speed.

**Me:** What about a variant of the build that has the same clear but more single-target and more defense?

**Bot:** [Something about adding Rational Doctrine, more armour and ES, better spectres, Kingmaker on AG, and so on. All grounded.]

### 2. Pushing harder content on HROC

**Me:** My HROC is doing great but I want to really push nightmare maps and juiced content. Any ideas?

**Bot:** Based on BalorMage's builds and progression paths, getting a Mageblood would obviously be a huge boost. As for smaller steps, what you can do is... [specific tips to increase damage, increase defense, and so on].

<!--
Template for a new thread:

### N. Short title

**Me:** ...

**Bot:** ...
-->
