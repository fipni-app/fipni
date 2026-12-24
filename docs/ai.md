# The AI helper (optional)

Fipni can use a small AI model to **find pages by meaning**, not only by their words. A search
for "how do I restart the backup" can then find a page called "Re-running the nightly copy",
which shares none of those words. That is how the same thing gets written twice, and the
helper makes it easier to notice.

It is **off unless you turn it on**, and everything else in Fipni works the same without it.

## What it does

The model turns each page into an *embedding*: a list of numbers that stands for what the text
is about. Pages about similar things get similar numbers. A long page is cut into pieces, each
with its own numbers, so that **all of it counts** ([below](#long-pages)). Fipni keeps the numbers
in its database and compares them. With the helper on:

- **Search** answers a second list beside the usual one, `by_meaning`: the pages closest in
  meaning to the words searched for, closest first, each with the part of the page that is
  closest ([api.md](api.md)). The word results are exactly as they are without the helper.
- **The health page** on the web page ([web.md](web.md)) shows the helper's part: where page
  text goes, how many pages are counted, whether the model reads enough at once, and the latest
  failure. **Pages that look alike** are added to the tidy-up check's near copies, there and for
  agents, marked by meaning.

It only reports. It never writes, changes or deletes a page, and it never decides anything: what
to keep is up to you and the agents.

## What is sent, and where

When the helper is on, Fipni sends to the address in `ai_url`, and nowhere else:

- **the text of every page in use**: its title and all of its text, a long page in pieces. Each
  page is sent once, and again after each change to it;
- **the words of every search** that has words in it;
- **the model's name**, when Fipni starts, to ask how much the model reads at once (at
  `/api/show`, which Ollama answers). Nothing from your pages goes with that question.

**Never sent:** the secrets store, agents' keys and invite codes, older versions of pages, the
trash, the activity log and to-dos.

Fipni refuses to save a page that looks like it holds a secret, such as a password or a key
([safety.md](safety.md)). That catches many mistakes, but it **cannot promise that nothing
private is in a page.** Read what your pages hold before you turn the helper on.

**Where the text goes depends on `ai_url`:**

- An address on this computer, such as `http://127.0.0.1:1234`: the text **stays on this
  computer**. This is the planned setup, below.
- Any other address, even another computer at home: the text **leaves this computer**. Fipni
  then says so when it starts and in `fipni setup show` ("Careful: ... is not this computer").
- An online service: **your page text is sent to that company.** A free service may keep what
  it is sent, use it to train its models, and change its terms at any time. Fipni has no
  setting for an online service's key, and none was tested.

Fipni sends only to `ai_url` itself: it ignores proxy settings and does not follow a redirect to
another address.

## Turning it on

Only you turn it on, on the web page's [Settings](web.md#settings), which asks for the web password,
or by editing `config.json` in the data folder. `fipni setup` never does it,
even when asked to (`fipni setup apply --ai-url ...` is refused), because the setup is run by an
agent, and sending your pages somewhere is your choice.

1. Start the model server and load an embedding model (the planned setup is below).
2. Fill in the two settings on the Settings page and save them, or add them to `config.json`:

   ```json
   "ai_url": "http://127.0.0.1:1234",
   "ai_model": "text-embedding-nomic-embed-text-v1.5@q8_0"
   ```

   `ai_url` is the server's address only: Fipni adds the path itself. It must start
   with `http://` or `https://`, with no name, password or path in it. `ai_model` is the
   model's name exactly as the server lists it.
3. If you edited `config.json`, restart Fipni. What you save on the Settings page counts at once.

On an install that runs as its own user ([own-user.md](own-user.md)), the file belongs to the
`fipni` user. To edit it, do it as that user, then restart ([on a Mac](own-user.md#on-a-mac), [on Windows](own-user.md#on-windows)):

```bash
sudoedit -u fipni /var/lib/fipni/.fipni/config.json
sudo /usr/local/bin/fipni service restart
sudo -u fipni /usr/local/bin/fipni setup show
```

**How you know it is on:** **Test AI connection** on the Settings page says whether the model answers.
Fipni's startup lines (`sudo journalctl -u fipni -n 30`) say "AI helper:
on. Page text and search words go to the model ... at ...", and `fipni setup show` says the same.
If a setting is wrong, Fipni does not start, and says which one. Within seconds the health page
shows pages being counted.

## Turning it off

Reset `ai_url` on the Settings page, or empty it in `config.json` (`"ai_url": ""`) and restart Fipni.
The startup lines then say "AI helper: off.
Fipni sends page text nowhere". `ai_model` can stay as it is, ready for next time.

The numbers already made stay in the database, unused and sent nowhere. If you turn it on again
with the same model, only the pages changed meanwhile are sent again; with another model, every
page is.

## The planned setup: LM Studio on this computer

This is the setup Fipni was built and tested with. Nothing leaves this computer, and there is
no account or key.

- **LM Studio**, with its local server at `http://127.0.0.1:1234`, which only this computer can
  reach. You start LM Studio; Fipni does not.
- **The model** `text-embedding-nomic-embed-text-v1.5@q8_0`, a small embedding model (768
  numbers per page).
- **Its context length at 2048 or more**: the most text the model reads at once, in *tokens*
  (pieces of words). Fipni makes its pieces of a page to fit in 2048. 8192, which Fipni was tested
  with, does no harm. With less than 2048, the end of some pieces would not count. To set it:

  ```bash
  lms load text-embedding-nomic-embed-text-v1.5@q8_0 --context-length 8192
  lms ps
  ```

  `lms ps` shows it under CONTEXT. (LM Studio's `/api/v0/models` was seen to report 2048 when it
  was 8192: trust `lms ps`.) To keep it the next time LM Studio starts, save it as the model's
  default: My Models, the gear icon next to the model.

For models whose name contains `nomic-embed-text`, Fipni adds the words the model expects in
front of the text: `search_document: ` before a page and `search_query: ` before a search.

Two things to know about LM Studio:

- **It loads one model at a time** when models are loaded on demand. Fipni asking for the
  embedding model can unload a chat model you loaded the same way.
- **It answers a wrong model name with whatever model is loaded.** Fipni checks the name in each
  answer and refuses numbers from any other model, so numbers from two models are never mixed.
  The health page then shows the failure.

**Ollama** works too: it was tried with its `nomic-embed-text`, which reads 2048 tokens at once.
The settings are then `"ai_url": "http://127.0.0.1:11434"` and `"ai_model": "nomic-embed-text"`.

## Long pages

**All of a page counts, however long it is.** A model reads only so much at once, and cuts the
rest without saying so. So Fipni cuts a long page into pieces, called *chunks*, and sends each by
itself. Each gets its own numbers.

- **A chunk is at most 4,000 characters**, and a page that fits in that is sent whole. Chunks are
  smaller for text that costs a model more tokens, such as logs, codes and Chinese, so that they
  fit in 2048 tokens. Fipni estimates the tokens. The estimate was measured with
  `nomic-embed-text`; it is not a promise for every text, or for another model.
- **Fipni cuts at a heading** when there is one far enough on; else between two paragraphs; and
  inside a paragraph only when it is too long itself.
- **Each chunk says where it belongs:** it is sent with the page's title, its nearest heading, and
  the last 200 to 400 characters before it, so that what is cut in two is not lost.

**Search by meaning** compares the words with every chunk. A page is listed once, as close as its
closest chunk, with that chunk's nearest heading and how it starts. What you look for can come
later in the chunk, even under another heading, so read the page.

**Does the model read enough?** Ollama tells Fipni how much its model reads at once, and the health
page says whether that is enough for a whole chunk, with a warning if it is not. Other servers,
LM Studio among them, do not say; the health page then gives the number of characters *sent*, as
Fipni cannot tell how many the model read. Fipni asks when it starts, so restart it after changing
the model's settings.

**Search by words** finds everything, to the end of every page, with the helper on or off.

Each chunk's numbers take about 3 KB in the database, and in each backup.

## Pages that look alike (0.9)

The [tidy-up check](tidy.md) (on the health page, with `fipni tidy`, and for agents) adds to its near
copies the pairs of pages whose *similarity* is **0.9 or more**, marked by meaning, closest
first, at most 50. Similarity goes from -1 to 1; the higher, the closer in meaning. It is not a
percentage.

0.9 was measured with the model above, on made-up pages:

| Two pages that are... | Similarity |
|---|---|
| a near copy, with one line added | 0.976 |
| a near copy, reworded | 0.969 |
| the same fact in other words | 0.791 |
| two decisions from the same template, about different things | 0.782 |
| on the same topic, with different content | 0.654 |
| unrelated | 0.474 |

Long pages are compared chunk by chunk: each chunk with the closest one of the other page, both
ways round, and the lower of the two results is the similarity. On Fipni's own docs, two different
long pages came out at 0.89 at most, and edited copies at 0.90 or more, except one pair: a copy
with half of it gone, and another with every fifth paragraph gone.

So 0.9 catches **near copies**: most likely the same page written twice. The same fact in other
words scores no higher than two pages that only share a template, so those are **not listed**;
look for them with search by meaning instead. The 0.9 was measured for this one model: another
model gives other numbers and would need measuring again.

## When the model is not there

The helper is never in the way. Pages are saved first and sent to the model in the background
afterwards, so with LM Studio closed, slow or giving errors:

- writes and search by words work as usual;
- search answers its word results, with a note (`meaning_note`) saying search by meaning did not
  run; Fipni waits at most 10 seconds for it;
- the health page shows the latest failure, and Fipni tries again every 30 seconds. Pages
  written meanwhile are sent once the model answers again.

**One page the model refuses does not hold up the others.** Pages go to the model in batches.
If the model answers a batch with an error, Fipni sends that batch's pages again one at a time.
A page refused while the others go through is named in Fipni's messages
(`sudo journalctl -u fipni`: "AI helper: page not sent; it waits until it changes", with its
path; not the activity log) and is left out until its text changes or Fipni
starts again; until then it counts as waiting on the health page. If every page fails on its
own too, the model is not working at all: no page is left out, and the failure shows as above.
If the model server does not answer at all, the pages are not sent one at a time.

The first request after LM Studio starts can be slow while it loads the model.

## Going back to an older Fipni

The version of Fipni with the helper adds one table to the database (migration 15), **whether or
not you turn the helper on**. Turning the helper off is not going back: Fipni without it works
the same with the table there.

To go back to a version from before the helper, you need the copy of the database that Fipni makes
before changing it, **`fipni.db.before-upgrade-from-14`** in the data folder. Keep the older
program before upgrading, then follow [backups.md](backups.md#going-back-to-an-older-fipni):
stop Fipni, copy the whole data folder somewhere safe, move `fipni.db`, `fipni.db-wal` and
`fipni.db-shm` aside, copy `fipni.db.before-upgrade-from-14` to `fipni.db`, put the older program
back, and start it. Make a backup just before upgrading too: if pages were edited after the
upgrade, that is the way back instead. backups.md says why, and what comes back without a word,
such as a key you revoked since.

**The version that counts whole pages** changes that table and adds another (migration 18), helper
on or off. The numbers made before stood for the beginning of each page only, so they go: with the
helper on, Fipni sends every page again by itself after the upgrade, and search by meaning leaves
out those still waiting, and says so. To go back to the version before it, the steps are the same
with the copy **`fipni.db.before-upgrade-from-17`**.
