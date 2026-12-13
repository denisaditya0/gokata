# Handoffs

One file per change that ships: `docs/handoffs/vX.Y.Z.md`, written before the
commit and committed with it. A handoff is self-contained context for the next
session — it should replace re-reading the conversation.

Keep it short. Sections that earn their place:

1. **State** — HEAD, tags, tree cleanliness, anything verified.
2. **What shipped** — the change in one or two lines, plus file map.
3. **Do NOT redo** — decisions that were settled and why (the expensive part).
4. **Doc corrections** — anything the docs previously got wrong.
5. **Next** — the next unit from DESIGN.md §10.2.

Rules: facts only, no narration; never paste diffs; if a claim was verified, say
how. The handoff describes the repo at the commit, so write it last.
