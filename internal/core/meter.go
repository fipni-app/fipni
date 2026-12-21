package core

// CharsPerToken is roughly how many characters make one token in the text
// agents exchange with Fipni. Fipni sees only its own traffic, so the token
// meter is an estimate of what Fipni costs an agent, not the agent's total
// usage.
const CharsPerToken = 4

// EstimateTokens turns characters into tokens, rounding up.
func EstimateTokens(chars int64) int64 { return (chars + CharsPerToken - 1) / CharsPerToken }

// CountTraffic adds one request's characters, sent and received, to the
// agent's count for today. The front door calls it for every request with a
// valid key, REST and MCP alike; it stores numbers only, never text.
func (s *Service) CountTraffic(who string, charsIn, charsOut int64) error {
	return s.store.AddToMeter(who, charsIn, charsOut)
}
