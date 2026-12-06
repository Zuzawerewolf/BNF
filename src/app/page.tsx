import { siteConfig } from "@/config/site";

export default function Home() {
  return (
    <main className="flex flex-1 items-center justify-center p-8">
      <h1 className="text-4xl font-bold">{siteConfig.name}</h1>
    </main>
  );
}
