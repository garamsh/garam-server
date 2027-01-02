import { prefsKo } from "./prefs.ko";
import { agentPageKo } from "./agent-page.ko";
import { settingsKo } from "./settings.ko";
import { placesKo } from "./places.ko";
import { botStatusKo } from "./bot-status.ko";
import { appsKo } from "./apps.ko";
import { accessLogKo } from "./access-log.ko";
import { auditKo } from "./audit.ko";
import { permissionsKo } from "./permissions.ko";
import { projectsKo } from "./projects.ko";
import { homeKo } from "./home.ko";
import { tasksKo } from "./tasks.ko";
import { teamsKo } from "./teams.ko";
import { teamsScreenKo } from "./teams-screen.ko";
import { orgsKo } from "./orgs.ko";
import { adminKo } from "./admin.ko";
import { botModelUsageKo } from "./bot-model-usage.ko";
import { botPluginsKo } from "./bot-plugins.ko";
import { botPortsKo } from "./bot-ports.ko";
import { botScreenKo } from "./bot-screen.ko";
import { connectionsKo } from "./connections.ko";
import { mailDomainsKo } from "./mail-domains.ko";
import { botMailKo } from "./bot-mail.ko";
import { slackChannelsKo } from "./slack-channels.ko";
import { slackLinkKo } from "./slack-link.ko";
import { orgBotsKo } from "./org-bots.ko";
import { modelRoutesKo } from "./model-routes.ko";
import { consoleKo } from "./console.ko";
import { controlKo } from "./control.ko";
import type { MessageKey } from "./en";
import { navigationKo } from "./navigation.ko";
import { peopleKo } from "./people.ko";
import { botProfileKo } from "./bot-profile.ko";
import { chatKo } from "./chat.ko";
import { coworkKo } from "./cowork.ko";
import { productsKo } from "./products.ko";
import { storeKo } from "./store.ko";
import { registeredBotsKo } from "./registered-bots.ko";
import { shellKo } from "./shell.ko";
import { seatsKo } from "./seats.ko";
import { skillsKo } from "./skills.ko";
import { componentsKo } from "./components.ko";

/** Korean for every English word, so a word missing fails the type check. */
export const ko: Record<MessageKey, string> = {
  ...adminKo,
  ...peopleKo,
  ...consoleKo,
  ...controlKo,
  ...registeredBotsKo,
  ...seatsKo,
  ...skillsKo,
  ...componentsKo,
  ...prefsKo,
  ...botProfileKo,
  ...chatKo,
  ...coworkKo,
  ...productsKo,
  ...storeKo,
  ...shellKo,
  ...navigationKo,
  ...botPluginsKo,
  ...botPortsKo,
  ...botScreenKo,
  ...botModelUsageKo,
  ...connectionsKo,
  ...mailDomainsKo,
  ...botMailKo,
  ...slackChannelsKo,
  ...slackLinkKo,
  ...orgBotsKo,
  ...modelRoutesKo,
  ...orgsKo,
  ...tasksKo,
  ...teamsKo,
  ...teamsScreenKo,
  ...homeKo,
  ...projectsKo,
  ...permissionsKo,
  ...accessLogKo,
  ...auditKo,
  ...appsKo,
  ...botStatusKo,
  ...placesKo,
  ...settingsKo,
  ...agentPageKo,
};
