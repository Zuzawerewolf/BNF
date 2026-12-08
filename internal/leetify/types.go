package leetify

// Campos da Leetify Public API (/v3/profile e /v3/profile/matches).
// Ponteiros: a API devolve null em vários campos, e um null não pode virar 0.
// Os valores são guardados como vieram; a interface só arredonda para exibir.

type Profile struct {
	PrivacyMode     string        `json:"privacy_mode"`
	Winrate         *float64      `json:"winrate"`
	TotalMatches    float64       `json:"total_matches"`
	FirstMatchDate  *string       `json:"first_match_date"`
	Name            string        `json:"name"`
	Bans            []Ban         `json:"bans"`
	Steam64ID       string        `json:"steam64_id"`
	Ranks           Ranks         `json:"ranks"`
	Rating          Rating        `json:"rating"`
	Stats           Stats         `json:"stats"`
	RecentMatches   []RecentMatch `json:"recent_matches"`
	RecentTeammates []Teammate    `json:"recent_teammates"`
}

// Ban é um ban do próprio jogador em outra plataforma (FACEIT, ESEA...), como o Leetify informa.
type Ban struct {
	Platform         string `json:"platform"`
	PlatformNickname string `json:"platform_nickname"`
	BannedSince      string `json:"banned_since"`
}

type Ranks struct {
	Leetify     *float64  `json:"leetify"`
	Premier     *float64  `json:"premier"`
	Faceit      *float64  `json:"faceit"`
	FaceitElo   *float64  `json:"faceit_elo"`
	Wingman     *float64  `json:"wingman"`
	Renown      *float64  `json:"renown"`
	Competitive []MapRank `json:"competitive"`
}

type MapRank struct {
	MapName string  `json:"map_name"`
	Rank    float64 `json:"rank"`
}

type Rating struct {
	Aim         *float64 `json:"aim"`
	Positioning *float64 `json:"positioning"`
	Utility     *float64 `json:"utility"`
	Clutch      *float64 `json:"clutch"`
	Opening     *float64 `json:"opening"`
	CTLeetify   *float64 `json:"ct_leetify"`
	TLeetify    *float64 `json:"t_leetify"`
}

// Em /v3/profile a precisão vem em 0–100 e o tempo de reação em ms.
type Stats struct {
	AccuracyEnemySpotted           *float64 `json:"accuracy_enemy_spotted"`
	AccuracyHead                   *float64 `json:"accuracy_head"`
	CounterStrafingGoodShotsRatio  *float64 `json:"counter_strafing_good_shots_ratio"`
	CTOpeningAggressionSuccessRate *float64 `json:"ct_opening_aggression_success_rate"`
	CTOpeningDuelSuccessPercentage *float64 `json:"ct_opening_duel_success_percentage"`
	TOpeningAggressionSuccessRate  *float64 `json:"t_opening_aggression_success_rate"`
	TOpeningDuelSuccessPercentage  *float64 `json:"t_opening_duel_success_percentage"`
	FlashbangHitFoeAvgDuration     *float64 `json:"flashbang_hit_foe_avg_duration"`
	FlashbangHitFoePerFlashbang    *float64 `json:"flashbang_hit_foe_per_flashbang"`
	FlashbangHitFriendPerFlashbang *float64 `json:"flashbang_hit_friend_per_flashbang"`
	FlashbangLeadingToKill         *float64 `json:"flashbang_leading_to_kill"`
	FlashbangThrown                *float64 `json:"flashbang_thrown"`
	HEFoesDamageAvg                *float64 `json:"he_foes_damage_avg"`
	HEFriendsDamageAvg             *float64 `json:"he_friends_damage_avg"`
	Preaim                         *float64 `json:"preaim"`
	ReactionTimeMs                 *float64 `json:"reaction_time_ms"`
	SprayAccuracy                  *float64 `json:"spray_accuracy"`
	TradeKillOpportunitiesPerRound *float64 `json:"trade_kill_opportunities_per_round"`
	TradeKillsSuccessPercentage    *float64 `json:"trade_kills_success_percentage"`
	TradedDeathsSuccessPercentage  *float64 `json:"traded_deaths_success_percentage"`
	UtilityOnDeathAvg              *float64 `json:"utility_on_death_avg"`
}

type RecentMatch struct {
	ID            string    `json:"id"`
	FinishedAt    string    `json:"finished_at"`
	DataSource    string    `json:"data_source"`
	Outcome       string    `json:"outcome"`
	Rank          *float64  `json:"rank"`
	RankType      *int      `json:"rank_type"`
	MapName       string    `json:"map_name"`
	LeetifyRating *float64  `json:"leetify_rating"`
	Score         []float64 `json:"score"`
	// Por partida, em /v3/profile: precisão em 0–100 e reação em ms.
	Preaim               *float64 `json:"preaim"`
	ReactionTimeMs       *float64 `json:"reaction_time_ms"`
	AccuracyEnemySpotted *float64 `json:"accuracy_enemy_spotted"`
	AccuracyHead         *float64 `json:"accuracy_head"`
	SprayAccuracy        *float64 `json:"spray_accuracy"`
}

type Teammate struct {
	Steam64ID          string  `json:"steam64_id"`
	RecentMatchesCount float64 `json:"recent_matches_count"`
}

// Contagens em float64: um "12.0" vindo da API não pode derrubar a partida inteira.
// Em /v3/profile/matches a precisão vem em fração 0–1 e o tempo de reação em segundos.
type Match struct {
	ID              string             `json:"id"`
	FinishedAt      string             `json:"finished_at"`
	DataSource      string             `json:"data_source"`
	MapName         string             `json:"map_name"`
	HasBannedPlayer bool               `json:"has_banned_player"`
	TeamScores      []TeamScore        `json:"team_scores"`
	Stats           []MatchPlayerStats `json:"stats"`
}

type TeamScore struct {
	TeamNumber float64 `json:"team_number"`
	Score      float64 `json:"score"`
}

type MatchPlayerStats struct {
	Steam64ID          string   `json:"steam64_id"`
	Name               string   `json:"name"`
	InitialTeamNumber  float64  `json:"initial_team_number"`
	MVPs               float64  `json:"mvps"`
	TotalKills         float64  `json:"total_kills"`
	TotalDeaths        float64  `json:"total_deaths"`
	TotalAssists       float64  `json:"total_assists"`
	KDRatio            *float64 `json:"kd_ratio"`
	TotalDamage        float64  `json:"total_damage"`
	DPR                *float64 `json:"dpr"`
	TotalHSKills       float64  `json:"total_hs_kills"`
	ShotsFired         float64  `json:"shots_fired"`
	RoundsCount        float64  `json:"rounds_count"`
	RoundsWon          float64  `json:"rounds_won"`
	RoundsLost         float64  `json:"rounds_lost"`
	Multi1k            float64  `json:"multi1k"`
	Multi2k            float64  `json:"multi2k"`
	Multi3k            float64  `json:"multi3k"`
	Multi4k            float64  `json:"multi4k"`
	Multi5k            float64  `json:"multi5k"`
	LeetifyRating      *float64 `json:"leetify_rating"`
	CTLeetifyRating    *float64 `json:"ct_leetify_rating"`
	TLeetifyRating     *float64 `json:"t_leetify_rating"`
	FlashbangThrown    float64  `json:"flashbang_thrown"`
	FlashbangHitFoe    float64  `json:"flashbang_hit_foe"`
	FlashbangHitFriend float64  `json:"flashbang_hit_friend"`

	// Em /v3/profile/matches a precisão vem em fração 0–1 e o tempo de reação em segundos.
	Preaim                        *float64 `json:"preaim"`
	ReactionTime                  *float64 `json:"reaction_time"`
	Accuracy                      *float64 `json:"accuracy"`
	AccuracyEnemySpotted          *float64 `json:"accuracy_enemy_spotted"`
	AccuracyHead                  *float64 `json:"accuracy_head"`
	SprayAccuracy                 *float64 `json:"spray_accuracy"`
	CounterStrafingShotsGoodRatio *float64 `json:"counter_strafing_shots_good_ratio"`
	UtilityOnDeathAvg             *float64 `json:"utility_on_death_avg"`
	HEFoesDamageAvg               *float64 `json:"he_foes_damage_avg"`
	HEFriendsDamageAvg            *float64 `json:"he_friends_damage_avg"`
	HEThrown                      float64  `json:"he_thrown"`
	MolotovThrown                 float64  `json:"molotov_thrown"`
	SmokeThrown                   float64  `json:"smoke_thrown"`
	FlashbangLeadingToKill        float64  `json:"flashbang_leading_to_kill"`
	FlashbangHitFoeAvgDuration    *float64 `json:"flashbang_hit_foe_avg_duration"`
	FlashAssist                   float64  `json:"flash_assist"`
	RoundsSurvivedPercentage      *float64 `json:"rounds_survived_percentage"`
	TradeKillOpportunities        float64  `json:"trade_kill_opportunities"`
	TradeKillsSucceed             float64  `json:"trade_kills_succeed"`
	TradedDeathOpportunities      float64  `json:"traded_death_opportunities"`
	TradedDeathsSucceed           float64  `json:"traded_deaths_succeed"`
}
