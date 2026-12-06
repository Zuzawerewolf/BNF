# BNF

Ranking de CS2 do grupo de amigos. Data Provided by Leetify.

Abas **Geral** (cards e Nota do Grupo), **Ranks** (rankings do melhor ao pior), **Mapas** (rank por mapa e desempenho do grupo) e a **página de cada jogador** (`/player/{steam64_id}`) com ranks, rating, stats, forma recente e histórico de partidas.

Next.js (App Router) + TypeScript + Tailwind + shadcn/ui + Recharts. Sem banco de dados.

## Como preencher `data/friends.json`

É a **única** fonte de jogadores: só estes IDs são consultados e exibidos.

```json
[
  {
    "nome": "zinnk",
    "steam64_id": "76561198344311994",
    "leetify_url": "https://leetify.com/app/profile/76561198344311994",
    "steam_url": "https://steamcommunity.com/profiles/76561198344311994"
  },
  {
    "nome": "FalleN",
    "steam_url": "https://steamcommunity.com/id/fallencs/"
  }
]
```

- `nome` é obrigatório (é o apelido mostrado no site).
- Informe pelo menos um entre `steam64_id`, `leetify_url` e `steam_url`.
- O ID é lido de `leetify.com/app/profile/{id}` e `steamcommunity.com/profiles/{id}`. Links de apelido (`steamcommunity.com/id/{apelido}`) são resolvidos pela Steam.
- Se `steam64_id` estiver presente, ele é usado direto.
- IDs repetidos dão erro com o nome dos dois amigos.

## Variáveis de ambiente

Copie `.env.example` para `.env.local`:

| Variável          | Obrigatória | Uso                                                                                                                                                 |
| ----------------- | ----------- | --------------------------------------------------------------------------------------------------------------------------------------------------- |
| `LEETIFY_API_KEY` | não         | Chave de [leetify.com/app/developer](https://leetify.com/app/developer), enviada no header `_leetify_key`. Sem ela a API funciona com limite menor. |
| `STEAM_API_KEY`   | não         | Chave da Steam Web API. Sem ela, avatar, nome e links de apelido vêm do XML público do perfil.                                                      |
| `USE_FIXTURES`    | não         | `1` lê `fixtures/` em vez de chamar o Leetify (para desenvolver sem bater na API).                                                                  |

## Rodar local

```bash
npm install
npm run dev        # http://localhost:3000
npm test           # Vitest
npm run lint
npm run build
```

`fixtures/` fica fora do git. Para usar `USE_FIXTURES=1`, salve lá uma resposta real de `GET /v3/profile` como `profile.json` e de `GET /v3/profile/matches` como `matches.json` (ou `profile.{steam64_id}.json` / `matches.{steam64_id}.json` para outros jogadores). Os testes que dependem desses arquivos são pulados quando eles não existem.

## Deploy na Vercel

1. Importe o repositório na Vercel (framework detectado: Next.js).
2. Em _Settings → Environment Variables_, adicione `LEETIFY_API_KEY` e `STEAM_API_KEY` se tiver. **Não** defina `USE_FIXTURES`.
3. Deploy. Para adicionar amigos, edite `data/friends.json` e faça um novo deploy.

As páginas são regeneradas no máximo a cada 8 h (cache dos dados do Leetify e da Steam).

## Regras do Leetify

Seguimos as [Developer Guidelines](https://leetify.com/blog/leetify-api-developer-guidelines/):

1. **Cache de no máximo 8 horas** (`revalidate: 28800`); depois disso os dados são buscados de novo.
2. **Sem histórico próprio:** nada é salvo em banco nem arquivado. Se a API parar de devolver algo, o site também para de mostrar.
3. **Atribuição:** logo oficial "Data Provided by Leetify" (sem modificação, em `public/leetify/`) no rodapé de todas as páginas, com link para `https://leetify.com/`, e link **"View on Leetify"** perto dos dados de cada jogador. Nenhuma sugestão de parceria ou patrocínio.
4. **Nome do app:** BNF. "Leetify" nunca aparece no nome nem o logo deles como ícone.
5. **Métricas do Leetify não são renomeadas, reescaladas nem recalculadas:** os valores aparecem como vêm da API (só arredondados para exibição; a exceção é `winrate`, que vem como fração e é mostrado em porcentagem, como no site do Leetify). A **Nota do Grupo** é uma métrica nossa, marcada como "não é do Leetify", e a tela "Como a nota é calculada" mostra pesos e fórmula (lidos de `src/config/score.ts`).

Atenção às unidades: em `/v3/profile` a precisão vem em 0–100 e o tempo de reação em ms; em `/v3/profile/matches` a precisão é fração 0–1 e o tempo de reação em segundos. Cada valor é exibido com a sua origem.
