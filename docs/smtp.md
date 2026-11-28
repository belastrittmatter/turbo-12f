# Email for `t12 ui`

The app emails sign-in links and invites. A link works once, for 15 minutes, and starts a 30-day session. Without
email, each link is printed in the terminal running `t12 ui`, which is fine for solo use and impractical for a
team.

## Settings

Put them in `~/.config/t12/env` (mode 600; `setup.sh` writes the file with these lines commented out):

```bash
T12_SMTP_ADDR=smtp.example.com:587      # host:port of the mail server
T12_SMTP_USER=factory@example.com       # the account that sends; empty for a server that needs no login
T12_SMTP_PASSWORD=...                   # its password or app password
T12_SMTP_FROM=factory@example.com       # the From address; the server must allow it for this account
```

`t12 ui` uses STARTTLS when the server offers it, and sends the password only over TLS (or to a server on
localhost). Restart `t12 ui` after changing the file.

## Providers

| Provider | `T12_SMTP_ADDR` | Account |
|---|---|---|
| Google Workspace or Gmail | `smtp.gmail.com:587` | The mailbox, with an app password (2-step verification on) |
| Amazon SES | `email-smtp.<region>.amazonaws.com:587` | SES SMTP credentials; the From address or its domain verified |
| Mailgun | `smtp.mailgun.org:587` | The domain's SMTP login |
| A local relay (Postfix) | `127.0.0.1:25` | Empty user and password |

## Check it

1. Start `t12 ui` and open the sign-in page in a private window.
2. Enter the address of an account the factory knows and send the link.
3. The mail arrives within a minute. If it does not, the terminal running `t12 ui` says
   `mail to <address> failed: ...` with the server's answer.

The sign-in page says the same thing for every address, so it never tells who has an account; check the
terminal, not the page, when a mail does not arrive.
