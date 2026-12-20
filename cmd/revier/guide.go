package main

// guide is what `revier guide` prints: all an agent needs to find a project
// and to work with another agent, on one page. The revier skill of an agent
// prints it, so it says what this binary does, and the skill repeats nothing.
// What one command does in detail stays with its --help.
const guide = `revier guide - use revier from an agent or a script

revier knows every project on this machine: its checkout, its windows and the
agents that run in it. The user types in one of those windows while you work.

Find
  revier list --match <word>             the projects a word names
  revier list --agents --json [<name>]   agents: address, name, status,
                                         activity, session, dir
  revier list --json <name>              one project: .[0].project.path and
                                         .git_url, and .[0].home, which is
                                         there only while the project is open
  revier events --by-project --days 3    the projects used lately, the one used
                                         on most days first, each with its
                                         conversations and their directories
Your own row of list --agents --json has the session $CLAUDE_CODE_SESSION_ID.
An agent with no address cannot be reached. One with no dir works in the
project's path.

Ask an agent
Use an agent of the list, or add one. Only an open project takes a new agent.
For one that is not open, give the user this command and stop: revier open
<name>. It also clones a missing checkout.
  a=$(revier agent new --no-focus -p <name>)    or an address from the list
  revier agent wait "$a" --until stopped --timeout 60
  revier agent prompt "$a" -- '<one line>'
  revier agent wait "$a" --until stopped --timeout <seconds>
  revier agent read "$a"                        or add --screen --lines 40
Prompt an agent only when the user asked you to reach it. It knows nothing of
your conversation: make the line complete, and put a long brief in a file.
wait prints the status it ended on:
  idle, done   at rest: read the answer
  error        the turn failed: read it, and tell the user
  blocked      it asks its user something: report that, and do not answer
Exit status 2 of wait is a timeout: the agent still works, or has not started.
Exit status 7 of prompt: the text arrived and no turn was seen. Do not send it
again, and do not trust the next wait. Look with read --screen: where the text
is still in the input line, the user must press Enter there.
Exit status 8 of prompt: the input line holds unsent text, and nothing was
typed. Tell the user.

Resume a conversation
  revier agent new --no-focus -p <name> --resume <session> [--dir <dir>]
--dir is the directory the agent worked in, when that is not the project's
path. It opens no tab when the conversation or the directory is gone, or when
the conversation already runs: then report the address of the agent that holds
it.
For a project on another machine, nothing of this is checked and --dir is
refused. Look first whether list --agents --json has the session. Afterwards
revier agent wait "$a" --until stopped --timeout 60 --json prints the session
the agent holds: one that is not yours is an agent with no conversation.

Rules
- A command marked * in revier help moves the user's windows. Do not run it:
  give it to the user. agent new --no-focus is the exception.
- Another project's checkout is read-only for you: no build, and no git
  command that writes. Its agent or the user makes the change.
- A project with .project.remote is on another machine, and so is its path.

More: revier help lists every command, revier <command> --help explains one.
`
