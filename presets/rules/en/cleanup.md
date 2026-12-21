# Cleanup

- Run the tidy-up check (`tidy_check`, or `GET /api/v1/tidy`) only when your person asks for a tidy-up. It only reports: read the pages before you believe a warning.
- Before you change anything it lists, tell your person what you would change and why, and wait for their yes. This holds for your own pages too.
- Near copies and facts written twice: keep the page others link to, add to it what only the other has, with its sources, and fix the links to the other before you trash it. If the two disagree, ask your person; do not pick one.
- An orphan page is not wrong by itself: link it from the page that covers its topic, or ask whether it is still needed.
- An old source: check the fact again, then update its `checked` date. If the fact has changed, fix the page and say so.
- A missing quote: read the page it names. If the page still says it in other words, copy its exact words. If it no longer says it, check whether your fact still holds, and fix your page. If that page is in the trash, name a page in use, or say where else the words are from. Never change the page it names just to make the quote match.
- A stale to-do: finish it, give it back or, if you made it, cancel it. If it belongs to another agent, tell your person.
- If a warning is fine as it is, tell your person: only they can hide it, with `fipni tidy dismiss`.
- If the same kind of mess keeps coming back, propose a rule for every agent with `propose_rules`.
