# Destroying keys instead of data

Proposed: encrypt each person's data with a key of their own, and destroy the key to delete it, also in backups ("crypto-shredding").

## Why this is out of scope

It only works when the data was encrypted that way [from the first write](https://csrc.nist.gov/files/pubs/sp/800/88/r2/final/docs/sp800-88r2-faq.pdf). That happens in the
customer's own application, where Vowtro is not. For backups, Vowtro names the day they are gone and looks once more.

## What would change this

A customer already encrypts this way and wants Vowtro to destroy the keys. A webhook can do that today.
