// render.mjs tira um print da HUD (cs-hud) para cada estado do GSI, com fundo transparente.
//
//   node render.mjs <url do cs-hud> <estados.jsonl> <pasta de saída>
//
// Cada linha do jsonl é um post do GSI como o CS2 mandou. O estado vai para o cs-hud pelo
// mesmo /gsi que o jogo usa, e o print sai como <pasta>/00001.png, 00002.png...
import puppeteer from 'puppeteer'
import fs from 'node:fs'
import path from 'node:path'

const [, , base, statesFile, outDir] = process.argv
if (!base || !statesFile || !outDir) {
	console.error('uso: node render.mjs http://127.0.0.1:31983 estados.jsonl saida/')
	process.exit(2)
}
const states = fs.readFileSync(statesFile, 'utf8').split('\n').filter(Boolean)
fs.mkdirSync(outDir, { recursive: true })

// O Premier não tem nome de time: o lado de quem está sendo seguido (alguém da matilha) vira a
// BNF, e o outro, os adversários.
const ours = process.env.BNF_HUD_NOSSO || 'Bad News Furs'
const theirs = process.env.BNF_HUD_DELES || 'Adversários'
const named = (raw) => {
	const st = JSON.parse(raw)
	const side = st.player?.team
	if (st.map && (side === 'CT' || side === 'T')) {
		for (const [key, mine] of [['team_ct', side === 'CT'], ['team_t', side === 'T']]) {
			if (st.map[key] && !st.map[key].name) st.map[key].name = mine ? ours : theirs
		}
	}
	return JSON.stringify(st)
}

const post = (body) => fetch(`${base}/gsi`, {
	method: 'POST',
	headers: { 'Content-Type': 'application/json', 'User-Agent': 'Valve/Steam HTTP Client 1.0 (730)' },
	body,
})
const frame = (page) => page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))))
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

const browser = await puppeteer.launch({ headless: true })
try {
	const page = await browser.newPage()
	await page.setViewport({ width: 1920, height: 1080 })
	// O primeiro estado vai antes de abrir a página, para ela já nascer com o mapa.
	await post(named(states[0]))
	await page.goto(`${base}/hud?transparent`, { waitUntil: 'networkidle0' })
	await sleep(1500)
	for (let i = 0; i < states.length; i++) {
		const res = await post(named(states[i]))
		if (!res.ok) throw new Error(`cs-hud recusou o estado ${i + 1}: ${res.status}`)
		await sleep(40)
		await frame(page)
		const out = path.join(outDir, String(i + 1).padStart(5, '0') + '.png')
		await page.screenshot({ path: out, omitBackground: true })
	}
} finally {
	await browser.close()
}
