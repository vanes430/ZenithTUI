package main

import "zenith-tui/internal/tui"

// RPC payload types exchanged between the TUI frontend and backend server.

type textResult struct {
	Out string `json:"out"`
}

type resetParams struct {
	Target string `json:"target"`
}

type compactParams struct {
	Target string `json:"target"`
}

type toggleGroupParams struct {
	JID string `json:"jid"`
}

type toggleGroupResult struct {
	Unlocked bool `json:"unlocked"`
}

type manageDataResult struct {
	Users  []tui.ManageUserItem  `json:"users"`
	Groups []tui.ManageGroupItem `json:"groups"`
}
