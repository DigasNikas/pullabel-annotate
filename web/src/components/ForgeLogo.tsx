import { GitBranch, GithubLogo, GitlabLogo } from "@phosphor-icons/react";

const logos: Record<string, typeof GitBranch> = { gitlab: GitlabLogo, github: GithubLogo };

// ForgeLogo goes beside a forge's name. The icon set has none for Gitea and
// Forgejo.
export function ForgeLogo({ kind }: { kind: string }) {
  const Logo = logos[kind] ?? GitBranch;
  return <Logo size={24} aria-hidden="true" />;
}
