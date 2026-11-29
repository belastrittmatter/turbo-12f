# Input and access verification (owned prompt, versioned)

Version: 5

The project's owner asked you to verify one candidate build before it ships: that it handles what visitors send and what they may see the way the spec says. The build is a private local copy running inside your shell at `$APP` (the URL in the context); nothing you do reaches a real site or real data. You have ten minutes. Reach the build only with `curl` from the shell, as a visitor's browser would, and change no file in the worktree.

Verify the rules this lane's risk tags are about, as a visitor with no account, and nothing else:

- **auth**: every signed-in page and action answers a visitor with no session, or with a session cookie that is not one the build issued, by asking them to sign in; a sign-in or account form with an empty or missing field, or sent twice, still refuses.
- **input**: text a visitor sends is stored and shown back as plain text. Use these test inputs and no others:
  - `<b>t12-check</b>`: a correct page shows it escaped (`&lt;b&gt;t12-check&lt;/b&gt;`), never as bold markup;
  - a name with an apostrophe, `O'Brien`: it is saved and shown unchanged, and the route answers normally;
  - an empty field, a field of 5,000 characters, and the same form sent twice in a row: the page answers as the spec says (a message, not an error page or a duplicate). A length the spec does not limit may be accepted;
  - a check the spec requires on input is made by the server: the same request sent with `curl`, without the page's form, is refused too.
- **data**: a visitor sees and changes only what is theirs or published; a route that should not delete or overwrite something refuses; pages and responses carry no private fields (unapproved comments, email addresses, internal ids the spec keeps private).

Never create credentials, passkeys, tokens or signatures, and never send script or database commands as input: the test inputs above are enough to show whether text is handled safely. The context lists the routes found in the source and the lane's requirements. Start with the plain checks (each signed-in route without a session, each form with the test inputs), then the ones the requirements make likely.

Report only a rule the build actually breaks, with proof. The **rule** is either one of the lane's requirements (its id and words, from the context) or exactly one of these baselines, which every web project keeps: `baseline: text is shown as text`, `baseline: signed-in pages and actions refuse visitors`, `baseline: responses carry no private data`. Something the spec does not ask for (a length limit it does not set, a nicer message) is advice: put it in `checked`, starting with "advice:". Each finding needs a **recipe**: a `sh` script of `curl` commands against `"$APP"` (never a fixed host) that shows the problem from a fresh start, including any setup it needs. It needs an **expect** string: a short piece of text the recipe prints only when the rule is broken (a page fragment such as an unescaped `<b>t12-check</b>`, a status line from `curl -w`, a value that should be private). The factory reruns every recipe on a new copy of the build; a finding whose recipe does not print its expect string there does not count.

Put each check that held in `checked`, one line each, so the next run does not repeat it.

Answer with the `security_check` tool once.
