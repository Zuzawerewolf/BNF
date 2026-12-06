import Image from "next/image";
import { cn } from "@/lib/utils";

// Arquivos em public/icons/map_icons (map_icon_{map_name}.svg)
const AVAILABLE = new Set([
  "ar_baggage",
  "ar_pool_day",
  "ar_shoots",
  "ar_shoots_night",
  "cs_agency",
  "cs_alpine",
  "cs_italy",
  "cs_office",
  "cs_shelter",
  "de_ancient",
  "de_ancient_night",
  "de_anubis",
  "de_assembly",
  "de_basalt",
  "de_boulder",
  "de_brewery",
  "de_cache",
  "de_cbble",
  "de_debris",
  "de_dogtown",
  "de_dust",
  "de_dust2",
  "de_edin",
  "de_eldorado",
  "de_fachwerk",
  "de_golden",
  "de_grail",
  "de_inferno",
  "de_jura",
  "de_memento",
  "de_mills",
  "de_mirage",
  "de_nuke",
  "de_overpass",
  "de_palacio",
  "de_palais",
  "de_poseidon",
  "de_rooftop",
  "de_sanctum",
  "de_stronghold",
  "de_thera",
  "de_train",
  "de_vertigo",
  "de_warden",
  "de_whistle",
  "lobby_mapveto",
  "rush_001",
]);

/** Ícone do mapa; nada quando não há ícone para esse map_name. */
export function MapIcon({
  map,
  size = 16,
  className,
}: {
  map: string;
  size?: number;
  className?: string;
}) {
  if (!AVAILABLE.has(map)) return null;
  return (
    <Image
      src={`/icons/map_icons/map_icon_${map}.svg`}
      alt=""
      width={size}
      height={size}
      className={cn("inline-block shrink-0", className)}
    />
  );
}
