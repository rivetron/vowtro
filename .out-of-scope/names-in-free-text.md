# Finding names in free text

Proposed: when Vowtro looks at rows, it also recognises people's names and addresses in notes and messages.

## Why this is out of scope

Patterns with a check digit or a fixed shape are rarely wrong. Names need a language model. It would make the image many times larger, be wrong often, and
work worst for Indian names and languages. A list full of wrong guesses is not read.

## What would change this

A small model that does well on Indian names, tested on real data that a customer allows.
