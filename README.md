# FormworkReturn — formwork &amp; scaffolding hire register

A free, single-binary tool for a formwork and scaffolding rental business: what went out, what came back, what came back damaged, what moved between sites — and what is **still on site with no return recorded**. It bills the hire on a day-counting convention *you* set and the bill prints, and it computes shortage and damage penalties from **your own agreement's terms**, never from a rate it made up.

It runs on your own machine, serves a small web interface from the binary itself, and stores everything in one local JSON file. It makes **no outbound network call of any kind**.

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/) — free tools for small businesses in India and the Philippines.

## What it does

Plywood, props, cuplock verticals and ledgers, spans and base jacks go out to a site on a challan, come back in part, come back bent, get moved to the next site without passing through the yard — and the loss surfaces at the year-end count, when nobody can say any more which site it went to.

This is the register in between.

- **An append-only movement ledger.** Issues, returns, transfers, and corrections. There is no edit path and no delete path anywhere in this tool. A mistake is corrected by a new entry that names and supersedes the old one, and both stay in the file with the reason beside them.
- **Every balance is derived.** Nothing outstanding is stored. Each time you look, the whole ledger is replayed in date order and returns are matched against the oldest open issue first. The data file holds movements and your catalogue and **no balance of any kind**, so there is nothing in it that can drift out of step with the ledger.
- **Quantities reconcile at all times**, per item per site: `issued + transferred in = returned + damaged + transferred out + outstanding`. A return bigger than what is out is **refused**, naming both numbers. A correction that would break the arithmetic is refused the same way, because the whole ledger is replayed before any entry is kept.
- **Days on rent, counted your way.** See below — this is the part that decides the bill.
- **Hire billed for any window**, per site or across the yard, with every line showing its own derivation: the first and last charged day, the raw span, the rate, the divisor and the arithmetic.
- **Shortage and damage penalties from your own terms**, each printing the rate, the quantity and the clause of your agreement it came from. Where no term has been recorded, the shortage is **reported without a figure** and the bill is stamped DRAFT — this tool ships no penalty rate and will not invent one.
- **Photographs at issue**, saved as plain files on this machine. They are the evidence behind a later damage claim.

## Who it's for

Formwork and scaffolding **rental dealers** and the **contractors** who hire from them, in India and the Philippines. The yards where the person who writes the challan is also the person who loads the lorry, and the only record of what site holds 200 props is a diary.

## Day counting — the number both parties actually argue about

Every rental dispute is a dispute about the number of days. This tool does not bury the convention in its arithmetic. You set it, it is stored with the register, it is printed on every bill, and the boundaries are tested.

| Question | Parameter | Shipped default |
| --- | --- | --- |
| Is the day material leaves the yard a charged day? | `chargeIssueDay` | **yes** |
| Is the day it comes back a charged day? | `chargeReturnDay` | **no** |
| Does a part day count as a full day? | `minimumDays` | **1** — so it does. Set it to 7 for a one-week minimum hire. |
| What does a rate quoted *per month* mean? | `monthBasis` | **30-day** — a month is exactly 30 days. The alternative is **calendar**. |
| Which units came back when only some did? | fixed: **FIFO** | a return clears the oldest open issue first |

**There is no industry-wide answer to any of these and this tool does not pretend there is.** The defaults are the commonest hire convention we could describe plainly; whatever you set them to is what the bill says.

What the defaults produce, and what the tests pin:

| Hire | Charged days |
| --- | --- |
| Out on the 2nd, back on the 3rd | 1 |
| Out and back on the same date | 1 — nought days of its own, lifted by the minimum hire |
| Out 1 March, back 11 March | 10 |
| Out 25 January, back 5 February | 11 |
| Out 28 February 2028, back 1 March 2028 | 2 — the leap day is a day |
| Out 28 February 2027, back 1 March 2027 | 1 — there is no leap day that year |
| Out 1 February 2028, back 1 March 2028 | 29 |
| Still out, asked about on the day of issue | 1 — the material is out today, so today is charged |

The two month bases **disagree, and that is the point**. A whole leap February on the calendar basis is one whole monthly rate; on the 30-day basis it is 29/30 of it. A calendar month from 31 January runs to the end of February — with the return day uncharged, out on 31 January and back on 28 February is exactly one month. A remainder beyond the whole months is pro-rated over the length of *its own* month: 29 days in a leap February, 31 in March.

**A transfer day is charged once, at the destination.** The spell at the origin ends the day before the transfer, whatever the issue-day and return-day settings are, so moving props between two sites never charges or loses a day. The lots keep their original issue date and their original rate: a transfer moves material, it does not restart the hire.

**Billing a long hire month by month adds up to exactly the same money as billing it once at the end.** The minimum hire is applied in the window that contains the *end* of the spell, and nowhere else, because the length of a spell is only known once it has ended. There is a test for this.

## Money

Every amount is an integer count of **minor units** — paise in India, centavos in the Philippines. There is no binary float anywhere in the money path. The unit is explicit in the data model (every field is named `…Minor`) and in the interface.

Each line is built as one exact whole-number numerator over one exact whole-number denominator — quantity × rate × days over the days in the rate's unit — and rounded **once, at the end of the line, half up away from zero**. Rounding each day of a month separately and adding the results is how twelve monthly bills stop matching a year, and the tool never does it.

## Quantities

Quantities are integers. Days are integers. Neither is ever a fraction.

| Reported as | Means |
| --- | --- |
| **outstanding** | issued, with no return recorded. Hire goes on accruing. **Never** reported as returned, at any as-of date, for ever. |
| **returned, serviceable** | back in the yard and available to issue again |
| **returned, damaged** | back in the yard and **out of serviceable stock for good**. Nothing in this tool puts damaged material back into serviceable stock. A repaired prop re-enters by your raising the owned quantity, which is a decision with a person behind it. |
| **transferred** | moved to another site without coming through the yard. Still outstanding, at the new site. |

An empty outstanding board **says which kind of empty it is**: nothing has been issued yet, or every issue has a return against it. Those are different answers and a tool that renders them the same way is the most dangerous thing in this catalogue.

If the dealer has recorded how many of an item they own, the yard figure is `owned − out − damaged`. If they have not, the tool says **"unknown"** rather than printing a confident nought. If more is out than is owned, it says so rather than clamping to zero.

## The rules it implements

This tool implements **commercial terms, not statute**. That distinction is the whole design.

| What | Where it comes from | What this tool does |
| --- | --- | --- |
| Hire rate, per day, per week or per month | **your rate card** | Entered per item. Copied onto every issue *at the moment of issue*, so changing a rate today never reprices material that went out in March. |
| Day-counting convention | **your hire agreement** | Parameters, above. Printed on every bill. |
| Shortage rate, per unit not returned | **your hire agreement** | Entered per item **with the clause it comes from**. A rate without a clause is refused at the form. Every penalty prints the rate, the quantity and the clause. **No rate is shipped and none is suggested.** |
| Damage rate, per unit returned damaged | **your hire agreement** | As above. |
| GST on a rental service (India) — the **SAC code** and the **rate** | **the current notifications, and your accountant** | **This tool asserts neither, and never will.** Both are typed in by you, with a note of where you checked them, and printed on the bill. |
| VAT (Philippines) — the rate, and whether you are VAT-registered at all | **the current rules, and your accountant** | As above. The same two fields serve both markets. |

**Nothing here establishes that any term is enforceable.** The tool computes what the agreed terms say. Whether a shortage charge can be recovered is a question for the agreement, and for whoever reads it — not for this software, and not for its author.

### Why there is no tax rate in this repository

The hire of formwork and scaffolding without an operator is a supply of **services**, and in India a services line on an invoice carries a Service Accounting Code. Which code, at what rate, is a question for the current notifications: the classification of leasing and rental services has been reorganised and the rate has moved. A wrong SAC on a rental invoice is a real filing problem, not a cosmetic one. The Philippine VAT rate, and the registration threshold below which a business is not VAT-registered at all, are the same kind of question.

So the tax profile ships **empty and unconfirmed**, and the blocking is **structural**: until you enter the code, the rate and the source, and tick the confirmation yourself, **every bill the tool produces is stamped DRAFT**, the CSV downloads with `DRAFT` in its filename, and the reasons are listed on the face of the bill. The tool does not check your figures and cannot. It records that *you* did, and prints the source you gave.

An unpriced penalty blocks the same way: a bill carrying a shortage with no agreed rate stays DRAFT, the line reads **NOT PRICED**, and the amount is **not** in the total. A shortage with no agreed term is still a shortage.

## Install and run

One binary, nothing outside the Go standard library. With Go 1.25 or later:

```sh
# build it once, then run the binary anywhere
go build -o formworkreturn .
./formworkreturn

# or run it straight from the source directory
go run .

# choose a different port or data file
./formworkreturn -addr 127.0.0.1:8137 -data ~/hire-register.json

# run the tests
go test ./...
```

Then open <http://127.0.0.1:8080/>. It binds to the loopback address, so it is not reachable from your network unless you deliberately change `-addr`.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-addr` | `127.0.0.1:8080` | Address to listen on. Loopback only. |
| `-data` | `./formworkreturn-data.json` | Path to the local data file. |

Start under **Catalogue**: add your items, with the rate and — if your agreement has them — the shortage and damage terms with their clauses. Add your sites. Then record what goes out.

## Where your data is stored, and who can read it

Two paths, both printed when the tool starts and both shown in the interface:

- **The register** — one JSON file at the path given by `-data`, holding your catalogue, your terms, your sites and every movement. Written with **owner-only permissions (0600)** and written **atomically** — to a temporary file in the same directory, then renamed into place — so an interrupted write cannot corrupt what you already had.
- **The photographs** — plain image files in `<data-file>-photos/`, a directory created **owner-only (0700)**, each file 0600, each named with **random hex** and nothing else, so no item, site, contractor or date appears in a filename, a log line or a directory listing.

**Who can read them: your own account on this machine, anyone with administrator access to it, and anyone who can read a backup of it.** That is the whole list, and it is your responsibility — the tool cannot make a shared machine private. There is no password on either path, because a password on a file your own account can read is theatre. Back both up by copying those two paths.

Nothing leaves this machine. The interface is embedded in the binary, the tool binds to loopback, and it makes **no outbound network call of any kind** — no account, no telemetry, no analytics, no update check, no third-party script, no external font. The photographs are served back only to the local interface, by this process, from the loopback address.

## Exports

Two CSVs, from the interface or from `/api/ledger.csv` and `/api/bill.csv`:

- **The register** — every movement as entered, superseded entries included and marked, with both the asserted date and the recording time. No balance is exported: a derived figure printed beside the movements it came from is two numbers that can disagree.
- **A bill** — every line with its own derivation, the day-counting convention, the return-matching rule, the rounding mode, and the DRAFT reasons where there are any.

**Both are this tool's own working layouts.** Neither is a prescribed form and neither follows any published specification — there is no statutory layout for a hire register or a rental bill in either market that this tool claims to follow. Check anything you file against the form you are filing it on.

## Scope and accuracy — what it does NOT do

- **It is not an accounting system.** It computes a bill for a window you choose. It does **not** record which bills you have issued, so check your own sales register before billing the same window twice.
- **It asserts no tax rate and no SAC or VAT classification code**, and it never will. See above.
- **It asserts no shortage or damage rate.** Those are your agreement's terms. An item with none recorded has its shortage reported without a figure.
- **It does not say whether your terms are enforceable.** It computes what they say.
- **It is not legal or tax advice**, it is not a filing service, it submits nothing on your behalf, and it is connected to no government or bank system.
- **It knows only what you typed in.** A movement you did not record cannot appear, and a date typed wrongly stays wrong. The quantities reconcile against each other; they do not reconcile against reality, and only a physical count does that.
- **It tracks quantities, not serial numbers.** It will tell you 34 props are outstanding at a site; it cannot tell you which 34.
- **One register, one currency.** There is no conversion anywhere in this tool and no rate between the two.
- **There is no sync.** The register is one file on one machine. Two people editing two copies will have two registers.

## Licence

MIT. See `LICENSE`.
