package session

// ProductionDCs returns the standard production DC endpoints of Telegram
// (public infrastructure). It is used only when a session format carries no
// server address (for example Pyrogram strings) or for a fresh bootstrap on
// a phone-migrate retry; configured DC lists remain authoritative when
// present.
func ProductionDCs() []DC {
	return []DC{
		{ID: 1, Address: "149.154.175.50", Port: 443},
		{ID: 2, Address: "149.154.167.51", Port: 443},
		{ID: 3, Address: "149.154.167.91", Port: 443},
		{ID: 4, Address: "149.154.175.100", Port: 443},
		{ID: 5, Address: "91.108.56.130", Port: 443},
	}
}
