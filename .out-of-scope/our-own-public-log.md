# A public log of our own for evidence

Proposed: publish the hash of every customer's evidence in a log that anyone can read, as browsers do for certificates.

## Why this is out of scope

It is a service that has to run for ever, and only adds trust once others watch it. A daily timestamp from an outside service proves the same thing
to an auditor, and nobody has to believe us. [ADR-0006](../docs/adr/0006-outside-timestamps.md) has the comparison.

## What would change this

An auditor does not accept timestamps.
