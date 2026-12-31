import "./lib/zod-policy";

import { watchForNewVersion } from "./lib/stale-tab";
import { wholeAnswers } from "./lib/whole-answers";

wholeAnswers();
watchForNewVersion();
