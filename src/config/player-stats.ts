import type { profileSchema } from "@/lib/leetify";

// Chaves literais do schema (o tipo do objeto "loose" aceitaria qualquer string).
export type StatKey = keyof (typeof profileSchema)["shape"]["stats"]["shape"];
export type StatItem = {
  key: StatKey;
  /** Rótulo em português; o nome original do campo aparece no tooltip. */
  label: string;
  /** Qual direção é melhor, para colorir a seta ↑/↓ contra a média do grupo. */
  better: "higher" | "lower";
};

// Seção 8.6 item 4. Valores do /v3/profile (precisão 0–100, tempo em ms), exibidos como vêm.
export const STAT_GROUPS: { title: string; items: StatItem[] }[] = [
  {
    title: "Mira",
    items: [
      {
        key: "accuracy_enemy_spotted",
        label: "Precisão com inimigo à vista",
        better: "higher",
      },
      { key: "accuracy_head", label: "Precisão na cabeça", better: "higher" },
      { key: "spray_accuracy", label: "Precisão no spray", better: "higher" },
      { key: "preaim", label: "Pre-aim", better: "lower" },
      {
        key: "reaction_time_ms",
        label: "Tempo de reação (ms)",
        better: "lower",
      },
      {
        key: "counter_strafing_good_shots_ratio",
        label: "Counter-strafe bom",
        better: "higher",
      },
    ],
  },
  {
    title: "Utilitária",
    items: [
      { key: "flashbang_thrown", label: "Flashes jogadas", better: "higher" },
      {
        key: "flashbang_hit_foe_per_flashbang",
        label: "Inimigos cegos por flash",
        better: "higher",
      },
      {
        key: "flashbang_hit_foe_avg_duration",
        label: "Duração média da cegueira",
        better: "higher",
      },
      {
        key: "flashbang_leading_to_kill",
        label: "Flashes que viraram kill",
        better: "higher",
      },
      {
        key: "flashbang_hit_friend_per_flashbang",
        label: "Aliados cegos por flash",
        better: "lower",
      },
      {
        key: "he_foes_damage_avg",
        label: "Dano de HE em inimigos",
        better: "higher",
      },
      {
        key: "he_friends_damage_avg",
        label: "Dano de HE em aliados",
        better: "lower",
      },
      {
        key: "utility_on_death_avg",
        label: "Utilitária ao morrer",
        better: "lower",
      },
    ],
  },
  {
    title: "Abertura",
    items: [
      {
        key: "ct_opening_aggression_success_rate",
        label: "Agressão de abertura CT",
        better: "higher",
      },
      {
        key: "t_opening_aggression_success_rate",
        label: "Agressão de abertura T",
        better: "higher",
      },
      {
        key: "ct_opening_duel_success_percentage",
        label: "Duelo de abertura CT",
        better: "higher",
      },
      {
        key: "t_opening_duel_success_percentage",
        label: "Duelo de abertura T",
        better: "higher",
      },
    ],
  },
  {
    title: "Trades",
    items: [
      {
        key: "trade_kills_success_percentage",
        label: "Trade kills com sucesso",
        better: "higher",
      },
      {
        key: "traded_deaths_success_percentage",
        label: "Mortes trocadas",
        better: "higher",
      },
      {
        key: "trade_kill_opportunities_per_round",
        label: "Chances de trade por round",
        better: "higher",
      },
    ],
  },
];
