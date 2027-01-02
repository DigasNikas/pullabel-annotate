// base is where the server put this page: "/acme" for a forge's, and "" at the
// root, where people choose one. It comes before every address in the app.
export function base(): string {
  return document.querySelector<HTMLMetaElement>('meta[name="pullabel-base"]')?.content ?? "";
}

// command is how whoever runs this server starts its commands. The server says
// so while it has no forge.
export function command(): string {
  return document.querySelector<HTMLMetaElement>('meta[name="pullabel-command"]')?.content ?? "pullabel-annotate";
}
