# GSTIN Bulk Validator + Vendor Filing-Risk Check

This is a free, single-binary tool. You paste a list of GSTINs. It checks each one offline for its shape, state code, PAN layout and check character. It then ranks the vendors behind them by the risk their invoices put on your **input tax credit**. A vendor counts as risky if it is cancelled or suspended, behind on GSTR-1 (its invoices will not reach your GSTR-2B), or behind on GSTR-3B (the tax your credit depends on has not been paid).

It is part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/), a set of free tools for micro and small businesses in India and the Philippines. Explainer: <https://sreenivas-sadhu-prabhakara.github.io/gstin-bulk-validator-vendor-filing-risk/>

## What it does

- **Bulk GSTIN validation, offline.** It takes one GSTIN a line, a spreadsheet column with names beside it, or GSTINs typed with spaces or hyphens. Header lines are skipped and duplicates are named. For each GSTIN it checks the 15-character layout, the state code, the PAN and the base-36 check character. A wrong check character comes back with the correct one for the first 14 characters. It also reports the state and the PAN holder type.
- **Overdue-return arithmetic.** For any as-of date, it finds the latest GSTR-1 and GSTR-3B periods past their due date, for monthly filers and for quarterly (QRMP) filers, and counts how many returns each vendor is behind.
- **ITC-risk ranking.** Invalid comes first, then cancelled, suspended and inactive, then active vendors scored on their filing lag. It flags the "files GSTR-1 but not GSTR-3B" pattern, statuses that have not been rechecked recently, and Rule 37A reversal dates. Each row carries plain-language reasons, each tagged with the provision it rests on, plus a suggested action. Ties are broken by ITC at stake.
- **Vendor master.** You can import status and filing dates from a CSV. Headings are matched loosely, and a bad row is skipped and listed without failing the file. You can also edit vendors by hand and export again. The ranked report downloads as CSV.
- **Interest exposure.** Given the ITC at stake on a vendor, it estimates the monthly interest if that credit is reversed after use, at a rate you set. All money is held in integer paise.

## Who it's for

- Procurement and accounts teams deciding whose invoices to hold before claiming ITC.
- CAs vetting a client's vendor master before a return or an audit.

## The named rules it implements

| Provision | What the tool does with it |
|---|---|
| CGST Act, s. 16(2)(aa); CGST Rules, rule 36(4) | Credit only on invoices the supplier has furnished in GSTR-1, so they reach GSTR-2B. A vendor behind on GSTR-1 is flagged with the first missing period. |
| CGST Act, s. 16(2)(c) | Credit depends on the tax actually being paid, which happens through GSTR-3B. GSTR-3B lag carries the heaviest weight. |
| CGST Rules, rule 37A | Names the oldest unfiled GSTR-3B period and the 30 September (after that financial year) by which an unfiled return triggers reversal. |
| CGST Act, s. 29 | Cancellation: ranked above every active vendor; the effective date is shown. |
| CGST Rules, rule 21A | Suspension: ranked just below cancellation. |
| CGST Act, s. 50(3) | Interest on credit wrongly availed and used. The rate is a setting (default 18% a year, **check current rules**). |
| CGST Rules, rule 46 | A tax invoice carries the supplier's GSTIN, so an invalid one is flagged. |

The due days (GSTR-1 on the 11th monthly or 13th quarterly; GSTR-3B on the 20th monthly or 22nd quarterly, and the 24th in some states) are **settings labelled "check current rules"**, because they are extended by notification. The score weights are this tool's own judgement, documented in `internal/risk/assess.go` and on the explainer page. They are not a legal test.

## Install and run

You need Go 1.25 or later. The tool uses only the standard library.

```sh
git clone https://github.com/Sreenivas-Sadhu-Prabhakara/gstin-bulk-validator-vendor-filing-risk.git
cd gstin-bulk-validator-vendor-filing-risk
go build .
./gstin-bulk-validator-vendor-filing-risk -addr 127.0.0.1:8080 -data ./gstin-bulk-validator-vendor-filing-risk-data.json
```

Open `http://127.0.0.1:8080`. The data file is created the first time you save something, with owner-only permissions, and it is written atomically.

A status sheet needs a `GSTIN` column. It can also have any of: `name`, `status`, `status_date` (date of cancellation or suspension), `last_gstr1`, `last_gstr3b` (written `10-2026`, `2026-10`, `Oct-2026`, or `never`), `frequency` (`monthly` / `quarterly` / `QRMP`), `itc_at_stake` (₹), `checked_on`, `note`.

Checks:

```sh
gofmt -l .      # prints nothing
go vet ./...
go test ./...
```

## Scope and accuracy

- **It never contacts the GST portal or any other server.** Status and filing dates are whatever you record, as of the day you record them. A GSTIN with nothing recorded comes back *unverified*. A correct check character proves only that a GSTIN is well formed, not that the registration exists or is active.
- It does not read GSTR-2A or GSTR-2B and does not reconcile invoices. "ITC at stake" is a figure you enter per vendor.
- It does not track invoice dates. For a cancelled vendor it shows the effective date and tells you to check the invoices dated on or after it.
- Filing status is the latest period filed for each return. Gaps earlier than that period are not detected. A quarterly filer's last period counts as the whole quarter it falls in. IFF uploads are not tracked separately from GSTR-1.
- Special registrations (TDS, TCS, UIN, non-resident, OIDAR) are recognised only as "valid check character, not the PAN layout". Their exact types are not decoded.
- The PAN holder type is reported only for the letters P, C, H, F, A, T, B, L, J and G. Any other letter is left blank rather than guessed.
- Writes to the local API need a custom header, so another website cannot post to the tool across origins. The server listens on loopback by default. Change `-addr` only if you mean to.
- This is a screening aid, not legal advice. Confirm on the portal and in GSTR-2B before you act.

## Licence

MIT. See [LICENSE](LICENSE).
