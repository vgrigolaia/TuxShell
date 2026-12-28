package onepassword

// agentPath never exists on Windows: 1Password's agent answers on the pipe Windows' ssh uses anyway.
const agentPath = ".1password/agent.sock"
