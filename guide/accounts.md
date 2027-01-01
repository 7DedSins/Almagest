# Accounts

| | |
|---|---|
| A browser | is signed out after 30 days without a visit, and after one year in any case |
| An app | stays signed in until you end it |
| A lost phone | end it under Settings, Your devices |
| Other readers | make their accounts under Settings, Readers. They see all libraries, and nothing about the server |
| A forgotten password | `docker compose exec almagest /almagest reset-password` prints a new one and signs all devices out |
| Wrong passwords | after 10 in 15 minutes, that address has to wait. Devices that are signed in do not notice |

When you make an account for a reader, Almagest makes the password and shows it once. You can block a reader and undo it
later, with all places in the books kept, or delete the account.

There is no account by e-mail, and nobody can sign up alone.
