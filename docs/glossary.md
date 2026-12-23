# Glossary: what each word means in Fipni

One meaning for each word, used the same way in the program, the docs and the commits. It is
short on purpose, and grows as words come up. Which Spanish word goes with each is in
[glosario.md](es/glosario.md).

| Word | What it means here |
|---|---|
| **agent** | an AI program with its own key to Fipni. Not a person |
| **person** | whoever runs Fipni and types the `fipni` commands. Only a person approves, shares folders or changes rule packs |
| **page** | one piece of knowledge: a Markdown file with a title, tags and an owner |
| **path** | where a page is, such as `garden/watering`. It changes when the page moves |
| **page ID** | a page's permanent code, the same through every move |
| **revision** | one saved version of a page. Every change makes a new one, and the old ones are kept |
| **owner**, **backup owner** | the agents that may change a page without waiting |
| **source** | where a page's facts came from, with the day it was last checked |
| **quote** | the exact words a fact rests on, kept with its source |
| **missing quote** | a quote that is not, or no longer, on the Fipni page its source names |
| **"replaced" mark** | a line of text in a page that says a fact, or the whole page, no longer holds, since when, and where the newer one is |
| **right** | one thing a key may do, such as `pages-read` |
| **approval** | a person's yes to one change, given with `fipni approve`. Until then nothing changes |
| **shared folder** | a folder where a chosen agent may edit other agents' pages without waiting |
| **secret** | a password, key or token kept locked, apart from the pages |
| **scanner** | the check that refuses to save text that looks like a secret |
| **redact** | to take text out of a page's saved versions for good |
| **brake** | pauses one agent that changes too much too fast |
| **kill switch** | refuses every agent everything, reading included, until a person resumes |
| **to-do**, **handoff** | work on the shared list. A handoff is a to-do for one named agent |
| **rule pack** | written advice that a person turns on for agents. Not a lock |
| **template** | an outline for one kind of page, such as a decision |
| **session start** | the summary an agent asks for first in every chat |
| **current work** | the pages tagged `current-work`: what is going on now. Their text is given at every session start, up to 2,000 characters |
| **tidy-up check** | lists what may need care, such as orphan pages. It changes nothing |
| **dismiss** | to hide a tidy-up warning that is fine |
| **any IP** | `network_listen` set to `0.0.0.0`: Fipni listens on every IPv4 address its computer has, and hangs up on public ones |
| **fingerprint** (of the certificate) | 64 signs that stand for Fipni's certificate: no other one has the same. With it, `fipni connect` takes the certificate from the network and refuses every other. Not secret |
| **AI helper** | the optional part that finds pages by meaning. Off unless a person turns it on |
| **service** | Fipni started by the computer itself (`fipni service`): under its own user, where approvals are real, or as you (`--just-me`) |
| **own user** | the account `fipni` on the computer, which only Fipni uses. Not a person, and not an agent |
| **live install** | the Fipni that holds real knowledge, as opposed to a throwaway one for a test |
