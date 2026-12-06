import { cn } from "@/lib/utils";

/** Link obrigatório perto dos dados de cada jogador (rosa #F84982, negrito). */
export function ViewOnLeetify({
  steam64Id,
  className,
}: {
  steam64Id: string;
  className?: string;
}) {
  return (
    <a
      href={`https://leetify.com/app/profile/${steam64Id}`}
      target="_blank"
      rel="noopener noreferrer"
      className={cn(
        "relative z-10 text-sm font-bold whitespace-nowrap text-leetify hover:underline",
        className,
      )}
    >
      View on Leetify
    </a>
  );
}
