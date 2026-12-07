// Package bnf guarda os arquivos que vão embutidos no binário.
package bnf

import _ "embed"

//go:embed data/friends.json
var FriendsJSON []byte
