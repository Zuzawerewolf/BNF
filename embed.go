// Package bnf guarda os arquivos que vão embutidos no binário.
package bnf

import _ "embed"

//go:embed data/friends.json
var FriendsJSON []byte

// ProsJSON são os pros brasileiros usados no comparativo da aba Pro.
//
//go:embed data/pros.json
var ProsJSON []byte
