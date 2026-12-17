#!/usr/bin/env node
// Entra uma vez na conta Steam do gravador e guarda o refresh token em BNF_GC_TOKEN_FILE (0600).
// Pede usuário, senha e o código do Steam Guard no terminal. A senha não fica guardada.
//
//   BNF_GC_TOKEN_FILE=~/.config/bnf-clipper/gc-token node login.js
'use strict';

const fs = require('fs');
const readline = require('readline');
const SteamUser = require('steam-user');

const tokenFile = process.env.BNF_GC_TOKEN_FILE;
if (!tokenFile) {
  console.error('defina BNF_GC_TOKEN_FILE com o caminho do arquivo do token');
  process.exit(2);
}
const rl = readline.createInterface({ input: process.stdin, output: process.stderr });
const ask = (q) => new Promise((res) => rl.question(q, res));

(async () => {
  const accountName = (await ask('Usuário da conta Steam do gravador: ')).trim();
  // A senha não aparece na tela enquanto é digitada.
  let muted = false;
  rl._writeToOutput = (str) => { if (!muted) process.stderr.write(str); };
  process.stderr.write('Senha: ');
  muted = true;
  const password = await ask('');
  muted = false;
  process.stderr.write('\n');
  const client = new SteamUser();
  client.on('steamGuard', async (domain, callback) => {
    callback((await ask(domain ? `Código do Steam Guard (e-mail ${domain}): ` : 'Código do Steam Guard (app): ')).trim());
  });
  client.on('refreshToken', (tok) => {
    fs.writeFileSync(tokenFile, tok, { mode: 0o600 });
    console.error('Token guardado em', tokenFile);
  });
  client.on('loggedOn', () => {
    console.error('Logado. Pode fechar (Ctrl+C) depois da mensagem do token.');
    setTimeout(() => { client.logOff(); rl.close(); process.exit(0); }, 3000);
  });
  client.on('error', (err) => {
    console.error('Erro:', err.message);
    process.exit(1);
  });
  client.logOn({ accountName, password });
})();
