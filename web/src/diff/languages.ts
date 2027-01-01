// highlight.js with the languages that highlight.ts names: its common ones,
// and those of them it doesn't count as common.
import hljs from "highlight.js/lib/common";
import dart from "highlight.js/lib/languages/dart";
import dockerfile from "highlight.js/lib/languages/dockerfile";
import elixir from "highlight.js/lib/languages/elixir";
import erlang from "highlight.js/lib/languages/erlang";
import haskell from "highlight.js/lib/languages/haskell";
import protobuf from "highlight.js/lib/languages/protobuf";
import scala from "highlight.js/lib/languages/scala";

for (const [name, language] of Object.entries({ dart, dockerfile, elixir, erlang, haskell, protobuf, scala }))
  hljs.registerLanguage(name, language);

export default hljs;
