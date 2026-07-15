# spendcli

A Bubble Tea CLI for importing bank transaction CSV files from `assets/`, storing them in SQLite, categorising transactions, and reviewing spending/savings reports.

## Run

Install Go 1.22 or newer, then:

```sh
go mod tidy
go run .
```

The app creates `spendcli.db` in the project root.

The UI responds to terminal size changes. Lists, forms, reports, and the transaction spreadsheet resize when you resize the terminal window.

Default categories include `Income`, `Expenses`, `Savings In`, and `Savings Out`. New uncategorised positive transactions are marked as `Income`; new uncategorised negative transactions are marked as `Expenses`. If an auto-marked transaction amount changes sign, the category switches between `Income` and `Expenses`. Manually chosen categories are preserved.

Accounts can be created from the Savings screen, for example `Savings`, `Investments`, or `Emergency Fund`. Categories can be marked as account transfers by entering a transfer direction (`in` or `out`) and account name when creating the category. Internal account transfers should be assigned to these account transfer categories, not `Income` or `Expenses`. Transfer categories are excluded from ordinary income/spend/net reports. Transfer `in` increases the linked account balance; transfer `out` reduces it.

## Keys

Global:

- `esc`: back/cancel
- `q`: quit

Main menu:

- `up/down`: move
- `enter`: open selected section

Transactions:

- `up/down/left/right` or `k/j/h/l`: move across cells
- `enter` or `e`: edit the focused cell
- `enter` on Category cell: open category dropdown
- `n`: add a new transaction
- `d`: delete selected transaction
- `/`: filter transactions by choosing a category from a list, then entering keyword/date range
- `x`: clear transaction filter
- `c`: set selected transaction category

Categories:

- `n`: add a new category
- `d`: delete selected category
- `up/down`: move between categories
- To create an account transfer category, enter category name, transfer direction `in` or `out`, and account name.

Reports:

- `1`: weekly periods
- `2`: monthly periods
- `3`: year-to-date category report
- `up/down`: choose a week or month
- `enter`: open category details for the selected week or month
- `b`: return from category detail to the week/month list

Savings:

- `n`: add a new account

Forms:

- `tab` or `down`: next field
- `shift+tab` or `up`: previous field
- `enter`: save

The transaction screen is spreadsheet-like. Move to the cell you want, press `enter`, edit the value, and submit. Moving to the Category cell and pressing `enter` opens a category dropdown.

Weekly and monthly reports first show selectable periods with overall income, spend, and net. Press `enter` on a week or month to see income by category and spend by category for that period, with overall income/spend/net shown above the category lists. Year-to-date opens directly with the same category breakdown plus overall totals.

## CSV Import

Copy bank CSV exports into `assets/`. The importer skips metadata until it finds the `Date,Unique Id,...` header and creates a stable dedupe key from:

```text
transaction date + unique id + description
```

Duplicate rows across repeated imports are ignored.
