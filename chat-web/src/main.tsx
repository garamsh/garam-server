import { StrictMode } from "react";
import { createRoot } from "react-dom/client";

import { App } from "./app";
import { wordsFor } from "./words";

// The design package draws dark under the `dark` class. A script sets
// it, since the policy lets the page carry no script of its own inline.
const dark = window.matchMedia("(prefers-color-scheme: dark)");
const theme = () =>
  document.documentElement.classList.toggle("dark", dark.matches);
dark.addEventListener("change", theme);
theme();

document.documentElement.lang = navigator.language;

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <App words={wordsFor(navigator.language)} />
  </StrictMode>,
);
