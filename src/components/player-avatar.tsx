import Image from "next/image";
import { initials } from "@/lib/names";
import { cn } from "@/lib/utils";

/** Avatar da Steam; sem avatar, mostra as iniciais do nome. */
export function PlayerAvatar({
  src,
  name,
  size = 48,
  className,
}: {
  src: string | null;
  name: string;
  size?: number;
  className?: string;
}) {
  const box = cn("shrink-0 overflow-hidden rounded-lg bg-secondary", className);
  if (!src) {
    return (
      <div
        aria-label={name}
        role="img"
        className={cn(
          box,
          "flex items-center justify-center font-display font-bold text-muted-foreground",
        )}
        style={{ width: size, height: size, fontSize: size * 0.4 }}
      >
        {initials(name)}
      </div>
    );
  }
  return (
    <Image
      src={src}
      alt={name}
      width={size}
      height={size}
      className={box}
      style={{ width: size, height: size }}
    />
  );
}
