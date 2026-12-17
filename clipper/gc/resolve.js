#!/usr/bin/env node
// Troca códigos de partida (CSGO-xxxxx-...) pelo link da demo no replay da Valve.
//
// Fala por linhas JSON: lê {"id":1,"code":"CSGO-..."} no stdin e responde
// {"id":1,"url":"http://replayNNN.valve.net/730/...dem.bz2","matchtime":1734400000,"matchid":"..."}
// ou {"id":1,"error":"..."} no stdout. A primeira linha é {"ready":true} quando o Game
// Coordinator do CS2 conectou. Os logs vão para o stderr.
//
// Entra na Steam com uma conta própria do gravador (não use a sua): o refresh token fica no
// arquivo de BNF_GC_TOKEN_FILE, gerado uma vez com `node login.js`.
'use strict';

const fs = require('fs');
const readline = require('readline');
const SteamUser = require('steam-user');
const GlobalOffensive = require('globaloffensive');

const tokenFile = process.env.BNF_GC_TOKEN_FILE;
if (!tokenFile) {
  console.error('BNF_GC_TOKEN_FILE vazio: rode `node login.js` uma vez');
  process.exit(2);
}
const refreshToken = fs.readFileSync(tokenFile, 'utf8').trim();

const client = new SteamUser({ autoRelogin: true, renewRefreshTokens: true });
const csgo = new GlobalOffensive(client);
const out = (obj) => process.stdout.write(JSON.stringify(obj) + '\n');
const log = (...a) => console.error('[gc]', ...a);

client.on('refreshToken', (tok) => {
  // A Steam renova o token de vez em quando; guarda o novo no lugar do velho.
  fs.writeFileSync(tokenFile + '.tmp', tok, { mode: 0o600 });
  fs.renameSync(tokenFile + '.tmp', tokenFile);
  log('refresh token renovado');
});
client.on('loggedOn', () => {
  log('logado na Steam');
  client.gamesPlayed([730]);
});
client.on('error', (err) => {
  log('erro da Steam:', err.message);
  process.exit(3);
});
csgo.on('connectedToGC', () => {
  log('conectado ao Game Coordinator');
  out({ ready: true });
});
csgo.on('disconnectedFromGC', (reason) => log('desconectado do GC:', reason));

const giveUp = setTimeout(() => {
  if (!csgo.haveGCSession) {
    log('o GC não conectou em 90 s');
    process.exit(4);
  }
}, 90000);
giveUp.unref();

client.logOn({ refreshToken });

// Um pedido por vez: a resposta do GC (matchList) não diz a qual pedido responde.
const queue = [];
let busy = false;

function next() {
  if (busy || queue.length === 0) return;
  if (!csgo.haveGCSession) {
    setTimeout(next, 1000);
    return;
  }
  busy = true;
  const req = queue.shift();
  let done = false;
  const finish = (obj) => {
    if (done) return;
    done = true;
    csgo.removeListener('matchList', onList);
    clearTimeout(timer);
    out(Object.assign({ id: req.id }, obj));
    busy = false;
    setImmediate(next);
  };
  const onList = (matches) => {
    const m = matches && matches[0];
    if (!m) return finish({ error: 'o GC não achou a partida' });
    const rounds = m.roundstatsall || [];
    const last = rounds[rounds.length - 1] || m.roundstats_legacy || {};
    if (!last.map) return finish({ error: 'a partida não tem demo (expirou ou não foi gravada)' });
    finish({ url: last.map, matchtime: m.matchtime || 0, matchid: String(m.matchid || '') });
  };
  const timer = setTimeout(() => finish({ error: 'o GC não respondeu em 30 s' }), 30000);
  csgo.on('matchList', onList);
  try {
    csgo.requestGame(req.code);
  } catch (err) {
    finish({ error: 'código inválido: ' + err.message });
  }
}

readline.createInterface({ input: process.stdin }).on('line', (line) => {
  let req;
  try {
    req = JSON.parse(line);
  } catch (_) {
    return;
  }
  if (!req || typeof req.code !== 'string') return;
  queue.push(req);
  next();
}).on('close', () => {
  client.logOff();
  setTimeout(() => process.exit(0), 500);
});
