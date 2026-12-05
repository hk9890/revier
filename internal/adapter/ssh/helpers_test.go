package ssh_test

// awkward are names a user may give a project or an agent that each shell
// on the way reads in its own way: a backtick, a backslash, a trailing
// backslash, quotes, a dollar and spaces.
var awkward = []string{"it's far", "back`tick", `back\slash`, `trail\`, `say "hi"`, "$HOME", "a  b", `'\''`}
