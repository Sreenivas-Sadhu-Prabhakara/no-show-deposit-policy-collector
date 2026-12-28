# No-Show Deposit & Policy Collector

Part of **Open MSME**, a catalogue of free, open-source tools for micro and small businesses in India and the Philippines (<https://sreenivas-sadhu-prabhakara.github.io/openmsme/>). Catalogue entry MSME-320.

## What it does

A homestay, small hotel or banquet venue writes its cancellation policy once. For each booking the tool then:

1. **Prepares a message** that states the policy in full, the deposit asked, your UPI ID (rupees) or GCash number (pesos), and asks the guest to reply `AGREE <policy code> <booking ref>`. You open it in WhatsApp (`wa.me`) or your SMS app and send it **yourself**. The tool sends nothing. A booking shows as sent only after you mark it sent.
2. **Logs consent to the exact text.** The policy code is the version number plus the first six hex digits of SHA-256 over the policy's disclosed wording. A consent is accepted only if it quotes the code of the version that booking was sent. A consent to another version is refused.
3. **Records the deposit** you say you received, with its UPI UTR or GCash reference number. The same reference cannot be counted twice.
4. **Issues a numbered acknowledgement** (R-0001, R-0002, …) for each payment. It carries the policy and the consent, or says plainly that no consent is logged.
5. **Works out the refund** once you record that the guest stayed, cancelled or did not arrive. It applies the version the guest was sent and shows the disclosed line it used, the days of notice, the arithmetic, what is still owed and what you keep.

Everything is one append-only register in one JSON file. Nothing is edited or deleted: a mistake is voided by a new entry that says why, and both stay visible. Totals are replayed from the entries, never stored. Each entry is SHA-256 chained to the one before (canonical form tagged `nsdpc-entry-v1`). The tool re-walks the chain on every load and before every write, and an edited file is reported with the number of the entry that no longer holds. That detects edits. It does not stop someone who can rewrite the whole file from rewriting the whole chain.

## Who it's for

Homestays, B&Bs, small hotels, resorts and banquet or event venues in India and the Philippines that take bookings by phone, WhatsApp or walk-in and have no booking engine to collect deposits.

## The named rules it implements

The tool hard-codes **no** rate, fee, limit, threshold or deadline. Every figure in a policy is the owner's own.

| Rule or standard | What the tool does | Source | Checked |
|---|---|---|---|
| India: Consumer Protection Act, 2019, s. 2(46) "unfair contract" lists terms requiring manifestly excessive security deposits, and penalties wholly disproportionate to the loss | Shown as a warning beside the policy form. The tool **does not** judge whether a policy is fair or enforceable. | PIB release on the Act's unfair-contract provisions, <https://pib.gov.in/PressReleasePage.aspx?PRID=1657006>; commentary at <https://www.taxclue.in/blog/section-2-consumer-protection-act-2019-definitions-unfair-trade-practice-unfair-contract-e-commerce-and-others/> | 29 Dec 2026, via secondary sources. The statute text itself was not read. |
| Philippines: Consumer Act, RA 7394, Article 52, unfair or unconscionable sales act or practice | Same warning. No judgement made. | RA 7394 text, <https://pcw.gov.ph/assets/files/2020/03/republic_act_7394.pdf>; WIPO Lex <https://www.wipo.int/wipolex/en/legislation/details/9574> | 29 Dec 2026, article title and scope via search results. The full factor list was not read. |
| UPI payment intent `upi://pay?pa=…&pn=…&am=…&cu=INR&tn=…` | Built in `internal/deposit/message.go` (`UPILink`), the only place the layout lives. | NPCI's own linking specification was not read. The same names (`pa`, `pn`, `tn`, `am`, `cu` on `upi://pay`) appear in Google Pay's India developer guide, which cites the "NPCI UPI Linking Specification": <https://developers.google.com/pay/india/api/android/in-app-payments> | 29 Dec 2026, secondary source only. **UNVERIFIED LAYOUT**, stamped as such in the interface. Test with your own UPI app. |
| GCash (BSP-supervised e-money) | No link is made: there is no public payment link for a personal account. The message gives the number and account name. | — | — |
| Cancellation disclosure before the deposit | The policy text is in the message the guest receives, and consent is tied to that exact text by its code. This is good practice. The tool does not claim it is what any statute requires. | — | — |

**The acknowledgement is this tool's own working layout.** It is not a tax invoice or GST receipt voucher (India), nor a BIR-registered invoice or receipt (Philippines). Ask your accountant whether one of those is also needed for an advance received.

## Money and rounding

Every amount is an integer count of minor units (paise or centavos), with the currency stored in the policy. No binary floats are used in any money arithmetic.

- A **percentage deposit rounds down** to the minor unit, in the guest's favour. A booking whose deposit would round to nothing is refused.
- A **percentage refund rounds up** to the minor unit, in the guest's favour, and the tool says when rounding moved the figure.
- Anything paid **above the deposit asked** is outside the policy and is refundable in full on a cancellation or no-show.
- Typed amounts accept a comma only as a thousands separator, in the Indian (`1,00,000`) or international (`100,000`) grouping. `1,5`, `1,00,00` and `80,50` are refused, quoting what was typed. More than two decimals is refused, never rounded.

Days of notice are **calendar days** from the date the guest gave notice to the check-in date. A step "7 days or more" includes exactly 7. The check-in hour is ignored.

## Install and run

Needs Go 1.25 or later, and nothing else.

```sh
go run . -addr 127.0.0.1:8080 -data ./no-show-deposit-policy-collector-data.json
# or
go build && ./no-show-deposit-policy-collector
go test ./...
```

Open the address it prints. It listens on the loopback address only and makes no outbound connection.

## Scope and accuracy: what it does NOT do

- **It sends nothing.** It prepares the text and opens your own WhatsApp or SMS app. It never marks anything sent on its own.
- **It verifies no payment.** "Received" means you said so and typed the reference. Check your bank or wallet app first.
- **It cannot host a link for the guest.** It runs on your machine and the guest cannot reach it. The message you send is the disclosure. A printable sheet is offered for a signature in person.
- **It does not judge your policy's fairness or legality**, and using it does not make anyone compliant.
- **It does not issue tax documents** (see above).
- **One machine.** There is no sync between devices.
- **Who can read the data.** The data file holds guest names, mobile numbers and payment references. It is written with permissions `0600`, so only your user account on this machine (and an administrator) can read it. No identifier appears in logs or in any file name the tool writes.
- Related Open MSME tools in the same sector: Commission-Free Direct Booking Page (MSME-060) and OTA Calendar Sync Guard (MSME-048). QR codes for UPI or QR Ph are done by the UPI / QR Ph Collection Board, not here.

## Licence

MIT. See `LICENSE`.
