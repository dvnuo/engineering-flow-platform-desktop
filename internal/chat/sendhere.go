package chat

// SendHere is SendFor for words whose work is to be done in this
// conversation and under its rules: a message that begins with the name of
// a skill or of an MCP server's prompt goes as SendFor sends it, and one that
// begins with the name of any other command is sent as it was written, not
// run. OpenCode (1.19.6) runs such a command as a subagent when the command
// says so (its own /review does, as does one whose agent is a subagent), in a
// conversation of the subagent's own that keeps none of this one's rules but
// those that deny.
func (h *Hub) SendHere(by string, alone bool, sessionID, text, model, variant string) error {
	ctx, cancel, err := h.request()
	if err != nil {
		return err
	}
	defer cancel()
	c, args, ok := h.asCommand(ctx, text)
	if ok && c.Source != "skill" && c.Source != "mcp" {
		agent, err := h.applyLevel(ctx, sessionID, "")
		if err != nil {
			return err
		}
		return h.prompt(ctx, sessionID, by, alone, []map[string]any{{"type": "text", "text": text}}, model, variant, agent)
	}
	return h.sendFor(ctx, by, alone, sessionID, text, model, variant, c, args, ok, nil, "")
}
