# Connectors and tools on this PC

The MCP servers of an agent's sandbox, the connectors a member has on the EFP
Portal, and how the connectors' command-line tools run on this PC for an agent
in a sandbox.

**Contents** ([all documents](../README.md#documentation))

- [Connectors](#connectors)
- [Tools on this PC](#tools-on-this-pc)
- [When a tool fails](#when-a-tool-fails)

## Connectors

The Connectors view has two groups, and a system such as Jira can be in both.

**MCP servers** come first: the ones of the selected agent's OpenCode (on
Lorica, the ones the platform provides inside the sandbox), each with its
state and a switch. Switching one off disconnects it, so the model no longer
sees its tools; the app remembers the choice per agent and applies it again
whenever it starts that agent's OpenCode. The app holds no credentials for
these: a server that needs sign-in is signed in to where the platform says.
They need no Portal.

**EFP Portal** is below them. Until someone signs in it is one row, marked
optional, whose page says what a sign-in adds. Signed in, the row carries the
member's name and is followed by the connectors they have on the Portal:
Image analysis, Jira, Confluence, GitHub, Jenkins, Nexus, HEET, AWS, Splunk
and PostgreSQL.
Each has a switch, off to begin with. The next section says how they work.

## Tools on this PC

**Signing in.** The EFP Portal row of the Connectors view signs the app in:
the app opens the Portal's approval page in the browser, the member presses
Allow there, and the Portal sends the browser back to a port the app opened
on this PC (127.0.0.1) with a code, which the app trades for a sign-in
together with a secret that never left it (PKCE). Sign out there, or remove
the PC on the Portal (account menu > Spark computers).

**What comes from the Portal.** The member's connectors, as their assistants
on the Portal get them: their own values where they customized a connector,
their group's or the platform's defaults where they follow those. For each
connector the Portal sends the tools' configuration with every credential set
apart, and the list of tools to download. The app asks again when it starts,
every 15 minutes, and when Refresh is pressed in the Connectors view.

**Changing a connector.** A connector's page in the Connectors view has its
settings, as the Portal's Connectors page has them, and the member changes
them there (the Portal's `/api/desktop/connectors/{id}`, its
`DESKTOP_CONTRACT.md` section 13). The Portal lays the form out, in the
member's language and with their values, and stores what the app sends
the way its own page does. Secrets never come back, not even the member's
own: the Portal only says whether one is set, so a token field reads
"Set by <group>; not shown", "Saved, not shown; empty keeps it" or "Not
set". A secret field left empty keeps what is stored, a new value replaces
it, and **Clear** (with Undo until the save) empties it. The app draws
whatever form comes, so a new connector or field needs no change in the app.
After a change the app asks for the connectors again, so the tools on this PC
get it at once. A connector the Portal does not offer as a form (or a Portal
older than that) shows a link to the Portal's page instead.

Whose the settings are is said in a band above the form. A connector that
follows the group's defaults is shown read-only there, and the band's button,
**Make it my own**, is the way to change it; on the member's own settings the
band has **Follow the group's default again**.

**Many instances.** A list of six saved cards or more (the accounts of AWS,
the instances of Splunk) is kept short: each card is one line, its name and what
else it says, until the member opens it, and a box above the list narrows it
to the cards that have every word typed there, in any field but a
credential. Ctrl+F goes to that box, and it stays in sight while the list is
scrolled. A card the member added or changed stays open and in the list
whatever is typed, and so does one just saved, until the next search.

**Testing a connector.** Every connector with a tool has a **Test**. It runs
on this PC, the way the assistant reaches the service: the connector's tool
with the saved settings. Where the settings are cards, each card has its own:
an instance of Jira, Confluence, Jenkins, Nexus, Splunk or PostgreSQL is
signed in to with `<tool> --instance=<name> --json auth test`, and an AWS
account with `aws-auth login --account=<name> --json`, which signs in and
then asks AWS who that is (so a test of an account leaves the assistant
signed in to it; the accounts are tested one at a time, whichever buttons
are pressed, and in turn with the assistants' own sign-ins: a test whose
turn did not come in time says "Another test, or an assistant, was still
signing in. Try this one again."). A connector that is one sign-in has one Test under its
fields: `auth test` of `inspect-image`, `heet` and `mobile-auto`, and for
GitHub `gh api user`, with the sign-in gh is given for that run alone.
BrowserStack has none while its settings name no account, only the phones of
this computer. The result says whom the service took the member for, or the
tool's own reason and hint when it refused. The Test the member presses is
always run, whatever sign-ins to AWS the assistants were refused (Tools on
this PC, Signing in to AWS). One that fails is not held against them, and
one that passes lets them sign in to that account again. The Portal's
Connectors page
tests from the Portal's network instead, which may reach places this PC does
not, and the other way round. A test uses what is saved (the tool reads what
the Portal last sent), runs while the connector is switched on here, and not
for a card that is switched off, since the assistant does not use it. Each
test is a line in `tools.log`.

**Switching a connector on** downloads its tools from the Portal (size and
SHA-256 checked) into `%LocalAppData%\Spark\tools\<tool>\<build>`.
Nothing is downloaded before that, and nothing is bundled with the app. A
tool the Portal rebuilt is fetched again; the old build keeps working until
the new one is there. The switches are per PC, for all agents.

**How the agent calls a tool.** The app writes a small script, `efp`, into
`<project>\.spark\bin` (and the same script under each tool's name) and
puts that folder on the PATH of the agent's OpenCode, with a short
instruction file (`.spark\TOOLS.md`) that lists the commands. In the
sandbox `jira issue get ABC-1 --json` (or `efp jira ...`; `aws` only as
`efp aws ...`, so the name stays free for the sandbox) writes the arguments
to a folder under `.spark\host`; the app, which watches that folder,
runs the real program on this PC and writes back what it printed and its
exit code. There is no question before a tool runs: a connector that is
switched on may be used. Exit codes of the app's own: 124 the tool ran over
30 minutes, 126 refused (not signed in, connector off, unknown tool), 130
cancelled. Every call is one line in `%APPDATA%\Spark\logs\tools.log`
(arguments, exit code, duration; never output), with the connectors'
credentials and the proxy's password taken out as it is written. A call that
fails also leaves a log of its own with all it printed ([When a tool fails](#when-a-tool-fails)).

**The app's folder is not the project's.** `.spark\TOOLS.md` says that
too, in a paragraph of its own that every agent gets, one with no connector
switched on and no instructions as well: `<project>\.spark` is Spark's own
(its tools, its settings for this agent, what its commands save) and no
part of the project, so the agent leaves it out of what it lists, searches,
cleans up or commits, changes and deletes nothing in it, and reads what is
there when it is pointed to it, as a skill of its kit points it to the
skill's own files. Before that an agent asked to tidy a
project took `.spark\server.gen`, `.spark\bin\efp` and the empty
`.spark\host` for the project's clutter, and an agent that deletes its
commands has no tools for the rest of the turn. The app writes the file each
time the agent connects and each time a connector is switched, and OpenCode
reads it again on every turn, so an agent that is running is told as well.
In a project that is a git repository the folder ignores itself
(`.spark\.gitignore` holds `*`): `git status`, `git add`, a commit and
`git stash -u` pass it by. `git clean -x`, `git clean -X` and `git stash
--all` take ignored files too and would take the folder. The paragraph gives
`git clean` the pathspec `-- . ':!.spark'`, which keeps the folder out of
both kinds; `-e .spark` keeps it out of `-x` only, and `-X` takes it as one
more ignored file. It names `git stash -u` for setting work aside: after
`git stash --all` the folder is gone until the stash comes back, and a stash
that comes back after Spark has written the folder again does not apply. `efp` with no argument
prints the file, or that no tools are switched on when it lists none.

**Who the member is.** Every assistant is told whom it works for, in the
same file after the commands and that paragraph (`MemberNote` in
`internal/hosttools/member.go`): the member's name, their username, which
is their account name in the company's systems (the staff number, where the
company signs in with one), and their GitHub login where the Portal says
it. They are what the Portal named at the sign-in (`user` in
`/api/desktop/profile`), so the note comes with the sign-in, changes when
the Portal says otherwise, and goes when the sign-in ends; OpenCode reads
the file again on every turn. A name is told on one line, at most 128
characters of it, and a GitHub login only when it is shaped like one.

The reason is the one the Portal has for telling its own assistants with
every chat (`portal_user`, the runtime's "Session user" block), and the
rules are those. A tool signs in with what the connector holds, and that is
often an account a group shares: `currentUser()` in a Jira query, `jira
myself`, GitHub's `@me` then answer for that account, and "my tickets"
comes back as the group account's. So the note says that those say whose
the credential is and not who the member is; that "my", "mine", "me" and
"assigned to me" are the member, to be searched for by their username
(`assignee = "<username>"`, `creator = "<username>"`, `gh search prs
--author <login>`, with the member's own names in the examples where they
can stand as they are); and that the search by the username comes first,
whoever the credential belongs to: only when it finds no such person is
the member asked which account is meant, and the credential's account is
not taken in their place without saying so. The Portal's desktop profile
sends no GitHub login today: until
it does, the note says that none was given, to try the username on GitHub
and to ask the member where GitHub does not know it. Nothing else about
the member is told: no e-mail address, no group, nothing from a connector.

**Credentials** stay on this PC and never enter the sandbox. The sign-in and
what the Portal sent are kept encrypted for this Windows account (DPAPI) in
`%APPDATA%\Spark\tools`. A tool gets a configuration file without
credentials (`tools\config\<connector>.yaml`, read-only) and the credentials
in its environment, and only those of its own connector. AWS credentials and
the kubeconfig that `aws-auth` writes are kept in `tools\aws` and
`tools\kube`, apart from the member's own `~\.aws` and `~\.kube`.

**Signing in to AWS** is done one at a time, and not again after the directory
has rejected it. `aws-auth login` signs in to the company's directory with the
connector's username and password and writes what AWS gives it to one
credentials file and one config file (`tools\aws`). Two sign-ins at once would
write the same files, and every sign-in the directory rejects is one more
failed logon at the member's account there, of which enough lock it. So an
assistant's `efp aws-auth login` waits for the turn that the Test of an
account's card holds. It waits for as long as the call itself may take (30
minutes) and no longer than the command that asked is there: one that did not
get the turn is told that another sign-in was still running and that nothing
was changed; one whose command was interrupted or is gone, or whose assistant
was disconnected, ends at once. A sign-in runs with the connector's settings
as they are when its turn comes.

After a sign-in that aws-auth says was rejected, Spark does not run the next
ones to that account, from any assistant. The model is told when it was
rejected and what aws-auth said, that Spark has stopped so that more failed
sign-ins do not lock the member's directory account, that nothing was changed,
not to try again, and to send the member to the AWS connector under
Connectors. Rejected means one thing: aws-auth's answer is not ok and its
error code is `auth_failed`, which it gives, with exit code 0, whenever the
program it signs in with (`adfs-assume`, `saml2aws`) ends with an error.
aws-auth cannot tell a wrong password from a role the account does not have or
a directory that could not be reached, so Spark takes every `auth_failed` for
the password, which errs on the side of fewer sign-ins. What aws-auth does
tell apart is held against nobody: `provider_missing`, `execution_failed`,
`invalid_args`, an account it does not know, settings it cannot read, a crash,
a sign-in that ran out of time or was stopped. The answer is read as JSON, as
YAML and as the one line of the table form.

One rejected account leaves the others free, since the trouble may be that
account's own. Two accounts rejected one after the other, with none signed in
to in between, are taken for the password, which is the same for every
account: no account is signed in to then. `login --all` is not run while any
account stands rejected; one that aws-auth itself stopped at the first account
stops `login --all` alone and leaves each account free by its name. An account
is the same account however it is asked for: by its name, its number or its
profile, or as the default when none is named, as aws-auth finds it in the
connector's settings.

Spark signs in again once the member has changed the connector's settings (a
field or the password), once a sign-in to the account has passed (the **Test**
of its card; after a `login --all` that named no account, a Test of any
account), and otherwise half an hour after the last rejection. Half an hour is
three times what an app waits between two sign-ins, and a common time for a
directory to forget failed logons after; how the member's directory is set is
not Spark's to know. What Spark knows of rejected sign-ins is kept in memory:
it starts afresh when Spark does.

Only a sign-in is held back. `aws-auth status`, `account list`, `eks
kubeconfig`, `auth login` (which stores a password and signs in to nothing),
`login --dry-run` and `login --help` run as before. The arguments are read the
way aws-auth reads them (the last of an option said twice counts, nothing
after `--` is an option, and before the command the argument after an option
that is not aws-auth's own is that option's value), and where the two could
differ a call is taken for a sign-in. A login with a `--format` aws-auth does
not know (it knows `table`, `json` and `yaml`) is not run: aws-auth would sign
in first and fail on the format afterwards, with an answer that says nothing
of the sign-in, so the model is told to run it again with `--json`. Each
sign-in that was not run is a line in `tools.log` with exit code 126 and the
reason. An app's `aws-auth login` takes no turn and is not held back: its own
limit of one sign-in to an account in ten minutes stands.

**GitHub** is the GitHub CLI, `gh`, which the Portal offers as it is
published (its build is the Portal's administrator's to give). It reads no
configuration file of the tools: for each run the app makes a folder under
`tools\gh` with the sign-in for the connector's host alone (github.com, or
the GitHub Enterprise Server the connector names) and removes it when the run
ends, so gh sends the token to that host and to no other one a command names,
and never uses the member's own sign-in, aliases or extensions. Its PATH is
its own folder alone, so it finds no git: the project folder is the
sandbox's to write, and git run there on this PC would carry out whatever
hooks and settings the sandbox put into `.git`. So gh reaches GitHub's API
only (issues, pull requests, Actions runs, releases, `gh api`), and the
agent names the repository with `-R owner/repo`; cloning, pushing and
checking out stay with the sandbox's own git. gh reads and writes files in
the project folder only: a command with an argument that leads outside it
(`-D ..\..`, `--input C:\x`, `-F body=@/etc/x`, a file to upload) is refused
with exit code 126, since a file gh wrote elsewhere, such as in the Startup
folder, would run outside the sandbox. The endpoint of `gh api` is an address
and is not checked; text that starts with `/` or holds `..` goes in a file
under `/workspace` (`--body-file`). `gh auth` (it would print the token),
`gh codespace`, and `gh alias`, `gh config` and `gh extension` (nothing gh
keeps outlasts one run) are refused too. When gh says it found no git, the
app adds a line that says so is on purpose, so the agent does not ask for git
to be installed.

**Image analysis** is `inspect-image`, which has AI Platform's vision model
read one image (a screenshot, a photo, a diagram, a chart; JPEG, PNG, WEBP or
GIF) with the AI Platform account of the member's Image analysis connector on
the Portal: `inspect-image inspect --image shot.png --prompt "..." --json`.
It signs in to AI Platform itself, trading the account for a short-lived
token that it keeps in a file and rewriting its configuration file each time.
So each run gets a copy of the configuration of its own under
`tools\inspect-image`, removed when the run ends, and the token is kept in
`tools\state\image_analysis`, which goes when the connector's settings change,
when it is switched off and at sign-out; the member's own inspect-image
settings and Copilot sign-in are never read. The image is sent to AI
Platform, so inspect-image reads and writes files in the project folder only:
an image, a `--prompt-file` or an `--out` that leads outside it, or through a
link or junction inside it, is refused with exit code 126, and so are
`--config`, `auth login` and `auth logout`. The text of `--prompt` is not a
path and is not checked. A Portal offers Image analysis to Spark 0.19.0 and
later.

**BrowserStack** is `mobile-auto`, which drives real Android and iOS devices
in BrowserStack's cloud with the account of the member's BrowserStack
connector on the Portal: it uploads a build, starts a device, observes the
screen, taps and types, takes screenshots, and records and replays tests
(`mobile-auto commands --json` lists it all). It keeps a device for the agent
with a helper it leaves running, and a private network with BrowserStack
Local, the tunnel it starts on this PC; both outlive the command that started
them. So mobile-auto runs in a job the connector keeps on Windows, and Spark
remembers its process groups on a Mac (stopping a mobile-auto command ends
that command alone). Those helpers read its configuration after the command
has ended, so mobile-auto gets a file of its own with the account in it,
readable by the member alone, and keeps its state beside it, both in
`tools\state\browserstack`. When the connector's settings change, when it is
switched off and at sign-out, Spark stops the helpers and removes the folder;
on Windows the helpers also end when Spark quits. BrowserStack lets a device
go once its idle time has passed. mobile-auto can type what a variable
holds into a device (`--text-env`), where a screenshot shows it, so it runs
with a few of this PC's variables that say where things are (the system,
the member's folders, the temporary folder, `BROWSERSTACK_LOCAL_BINARY`), the
PATH and the proxy, and no credential but the proxy's own user name and
password when the member's proxy has them; `--text-env` itself is refused, as are
`--config`, `auth login`, `auth logout` and the commands mobile-auto runs
itself (`_keepalive`), wherever they come among the arguments. Its files stay in the project
folder as for inspect-image: every argument but the text of a text option
(`--text`, `--name`, `--appium-value`, the ids and durations) must lead into
it, not through a link, and what it collects goes to `.spark\mobile-auto\artifacts`,
where a link anywhere stops it.
What it observes stays on this PC; the agent takes a screenshot into the
project to look at the screen, as `.spark\TOOLS.md` says. A Portal offers
BrowserStack to Spark 0.30.0 and later.

**Phones of this computer.** The same connector also reaches the phones,
emulators and simulators connected to this computer, when its settings on the
Portal switch Local devices on (offered to Spark 0.36.0 and later; a member
with Local devices and no BrowserStack account gets a connector that reaches
only these). mobile-auto drives them through Appium, and lists them with adb
and, on a Mac, Xcode's tools. None of these is Spark's to hand on (Google's
licence keeps adb from being passed on, Xcode comes from Apple, Appium and its
drivers are an npm install), so they are the member's own: Spark finds them
(PATH, `ANDROID_HOME` / `ANDROID_SDK_ROOT`, the usual install folders,
`JAVA_HOME`), and runs the member's Appium itself, on the loopback address
only, on a port of its own, when a command may reach a phone of this
computer; it stops Appium when Spark quits or no session has used it for 15
minutes. mobile-auto is told where Appium answers and where adb is
(`local_devices.appium_url`, `local_devices.adb` in its file of settings).
The connector's card has a check of this computer: adb, the phones adb sees
(and one that waits for the member to allow USB debugging), the Android SDK,
Java, Node.js, Appium and its UiAutomator2 driver, and on a Mac Xcode, its
simulators and the XCUITest driver; each missing piece says how to get it,
with the command to copy where there is one. The card also starts and stops
Appium, shows its log, and runs Appium's own check of a driver
(`appium driver doctor`). An iPhone is signed with the Apple Team ID and the
WebDriverAgent bundle id from the connector's settings. iPhones and iOS
simulators need a Mac with Xcode; on Windows the phones of this computer are
Android ones alone (BrowserStack's iPhones are offered there as anywhere).

**Network.** How the tools reach the network is the member's choice under
Connectors > This computer > Proxy. The choice is kept on this computer
(`tools\proxy.json` in the app's folder) and never sent to the Portal, whose
own proxy setting belongs to its servers and is not used here. The next tool
run follows a change, without a restart; a run already going on keeps what it
started with.

- **System proxy**, the default: this PC's proxy settings (Windows' own, a
  proxy script included), turned into `HTTPS_PROXY`, `HTTP_PROXY` and
  `NO_PROXY` for each tool; when the app itself was started with those
  variables, they win. For AWS the addresses asked about are the sign-in
  page, AWS's sign-in (`sts.amazonaws.com`) and that of each region the
  connector names, and the one of the region this computer names
  (`AWS_DEFAULT_REGION`), where an account with no region of its own signs in.
- **No proxy**: every tool starts with `NO_PROXY=*` and no proxy variable,
  and mobile-auto and BrowserStack Local are told not to look for one
  (`disable_proxy_discovery`). The recording core behind the Mobile tab still
  reads Windows' proxy setting by itself when it is given none.
- **This proxy**: one HTTP proxy (`host:port` or `http://host:port`, an IPv6
  address in brackets), or one reached over TLS (`https://host:port`, kept
  with its scheme); a SOCKS proxy is refused. It serves every address but `localhost`,
  `127.0.0.1`, `::1` and the ones the member lists to reach directly: host
  names, `.domain` or `*.domain` (kept as `.domain`) and single IP addresses.
  Ranges (`10.0.0.0/8`, `10.*`) and `<local>` are refused: not every tool
  reads them (the AWS CLI does not), so the same address would go two ways.
  A user name and password, when the proxy asks for them, go into the proxy's
  address in `HTTPS_PROXY` and `HTTP_PROXY`, each byte other than a letter, a
  digit and `-._~` written as `%XX`. Both hold printable ASCII alone (the AWS
  CLI cannot send other characters to a proxy), and the password neither
  begins nor ends with a space (mobile-auto would take it off). mobile-auto
  gets the proxy in its settings (`browserstack.http_proxy`,
  `browserstack.local`) and the user name and password in `SPARK_PROXY_USER`
  and `SPARK_PROXY_PASSWORD`. mobile-auto and BrowserStack Local reach a
  proxy over plain HTTP alone: with an `https://` one the proxy fields that
  came from the Portal are taken out and none are written, and the page says
  that the Mobile tab and BrowserStack Local need an `http://` proxy. The
  password is sealed for this Windows account
  and never shown again: an empty box keeps it, Remove the saved password
  forgets it, and a new address or user name leaves it behind, so it goes to
  no proxy but the one it was saved for. It is replaced by `••••••` in what a
  tool prints, in the record of what ran and in what a Test says; one shorter
  than eight characters only where it comes with its user name, so that it
  does not take the digits out of an issue key.

The app's own requests to the Portal and its updates follow the system's
proxy whatever is chosen, and so does the browser beside a conversation; app
publishing's requests to GitHub follow the choice, as the GitHub connector's
`gh` does, and trust what the Test trusts, for the address and for an
`https://` proxy alike. With the System proxy choice they skip the proxy for the
exceptions in Windows' setting, as the tools do, which the app's requests to
the Portal do not. The section's Test reaches an address (one of the member's
connectors' is filled in) the way a tool would with the setting as the form
has it, saved or not, trusting what the tools trust (this computer's
authorities and the file below), and says how it went: reached, with the
answer's status; the proxy asked for a sign-in (407); the proxy refused to
open the way there (403 or another 4xx); the proxy could not be reached; the
proxy could not reach the address (502, 503 or 504, or no answer); a
certificate the tools do not trust; or, for an `https://` proxy, that it
speaks plain HTTP: its TLS handshake failed before any certificate came (the
first answer was not TLS, the connection ended, or an alert came). That one
offers a button that changes the address to `http://`; nothing is saved until
Save.

**Certificates.** The AWS CLI and the sign-in helper `aws-auth` starts
(`adfs-assume`) are Python programs that carry a list of certificate
authorities of their own and read no system store. On a network that
re-signs HTTPS with the company's own authority they refuse AWS
(`CERTIFICATE_VERIFY_FAILED: unable to get local issuer certificate`) while a
browser on the same computer works. So every tool is started with
`AWS_CA_BUNDLE` naming a file the app makes after each refresh: the Portal's
list (the public authorities, then the company's own that the deployment
added), then the authorities this computer trusts that the list does not
hold (Windows' certificate stores of trusted roots, the member's and the
machine's, less what Windows was told to distrust; on a Mac the certificates
of the System keychain that the administrator's trust settings trust). The
file is under `tools\certs` in the app's folder; a new one leaves the last in
place until the change after, for a tool still running, and signing out takes
them away. Without the Portal's
list there is no file and the tools keep their own lists: the variable
replaces a program's list, and one without the public authorities would
refuse every address the network leaves as it is. A member who set
`AWS_CA_BUNDLE` themself keeps theirs. The Go tools read the system's store
already and need none of this.

## When a tool fails

**A log of each run that fails.** A run of a connector's tool fails when its
exit code is not 0 or its JSON answer says `ok: false` (for aws-auth also a
sign-in AWS did not confirm, and a run in which aws-auth wrote a log of its
own), and a card's Test that says it failed. Each such run leaves one file in
`%APPDATA%\Spark\logs\runs` (on a Mac, `logs/runs` in Spark's own folder),
named by when it ran (UTC), the tool and a short random id: an assistant's
command, an app's call, a card's Test, the AWS console sign-in and Image
analysis alike. A run that goes well leaves none. The log has:

- the time in Hong Kong, Spark's version, the build of the tool that ran
  next to the one the Portal offers, the system, the assistant, the
  connector, the tool's path, its arguments, the folder it ran in, the exit
  code and how long it took;
- the environment the tool was given: `AWS_DEFAULT_REGION` and
  `AWS_REGION`; `AWS_CA_BUNDLE` with the file's size and SHA-256;
  `HTTPS_PROXY`, `HTTP_PROXY` and `NO_PROXY` as scheme, host and port
  only; where the tool's `PATH` finds `adfs-assume` and `saml2aws`; and
  the names of the other variables, without their values;
- all the tool printed, standard output and standard error.

**What a log never holds.** Every credential Spark gave the tool for that
connector (each token and password of six characters or more) shows as
`••••••`, as it is, URL-escaped (also in a URL's user info, and with
small-letter escapes), JSON- and %q-escaped and in base64, also inside a longer base64
text such as a Basic sign-in of `user:token`; so do a proxy's user name and
password, and every form of the proxy's password the tool was handed, in the
arguments too. A log is 2 MB at most: a longer one keeps its start and its end and
says how much was cut between them, and a credential a cut goes through
leaves no part of it on either side. The newest 50 logs are kept. The folder
and the files are the member's alone (modes 0700 and 0600 where the system
has them). A log that cannot be written changes nothing about the run, and
the assistant is given what it was given before.

**A tool's own log.** A tool says far more in its own log than in its
answer: aws-auth's answer keeps the first 1000 characters of what the
sign-in helper `adfs-assume` said, for one. Spark starts every connector's
tool with `EFP_TOOL_LOG_DIR` naming `tools\state\aws-auth-logs` in its
folder (the name it had when only aws-auth wrote there), and aws-auth with
`AWS_AUTH_LOG_DIR` naming the same folder as well, which aws-auth reads
first and an older aws-auth reads alone. A tool that knows the variable,
such as aws-auth, mobile-auto or browser, writes a full log of each command
that fails there, as `<tool>-<UTC time>-<command>-<pid>.log`, with `-2` and
on before `.log` when the name is taken (its own credentials taken out
already; each tool keeps its newest few itself; aws-auth's are 2 MiB at
most, and it logs its `login`, `status`, `console` and `eks` commands).
Each such file named for the tool that ran and its process (its `<pid>`)
that is new or changed since the run began is added to the end of that
run's log, through the same redaction, and makes the run one that failed
even when it answered `ok: true` with exit code 0 (a sign-in AWS did not
confirm, one account of `login --all` that failed). A file named for
another tool, or for another process, is left out: the time after the
tool's name tells `aws-…` from `aws-auth-…`. Neither the answer nor the
assistant hears of the folder. A tool that does not know the variable
writes nothing there, and the log of its run has only what it printed.
The variable is set after a tool's own environment, so mobile-auto and gh,
whose environment starts afresh, are handed it too. Every connector's tool
runs on this computer; the sandbox has only the commands that hand a
request to Spark.

**Copy details.** A card's Test that fails shows **Copy details** under the
reason, which puts the log of that run on the clipboard: all of it, or its
first and last 100 KB when it is longer. The page asks for a log by an id
that names a file of `logs\runs` and nothing else.

**Export diagnostics.** Settings, then **Keys and commands**, has **Export
diagnostics…**: it asks where to save `Spark-diagnostics-<date>.zip` (the
date in Hong Kong), then says where the file went and that the member can
send it to the person helping them. The zip holds `summary.txt` (Spark's
version, the system, the tools' builds, the Portal's host, whether the
member is signed in, and each connector with its switch and state), the run
logs, `tools.log` and `tools.log.1`, and Spark's other logs in `logs`
(such as `appium.log`; of a longer one its last 8 MB). Every file goes
through the same redaction, with the credentials of all the member's
connectors. It never holds the credentials Spark keeps, the profile the
Portal sent, sealed secrets, browser profiles, conversations or files of a
project folder. Signed out, Spark does not have the credentials to take
out, so the zip holds the run logs (written without them) and
`summary.txt` alone, which says to sign in to include the other logs.
