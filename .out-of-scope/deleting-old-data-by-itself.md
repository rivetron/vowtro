# Deleting old records by themselves

Proposed: when the time that a system may keep its data is over, Vowtro deletes the old rows without anyone asking.

## Why this is out of scope

One wrong rule would hit every customer of a company at once, and what is deleted does not come back. Today every deletion is about one person,
and somebody approves it.

## What would change this

First a report that only counts, such as "1,240 rows are past their time". It needs a date column and a number of days for each table. If customers use that
for a few months and ask for more, an approver could release each run.
