import { prefsEn } from "./prefs.en";
import { agentPageEn } from "./agent-page.en";
import { settingsEn } from "./settings.en";
import { placesEn } from "./places.en";
import { botStatusEn } from "./bot-status.en";
import { appsEn } from "./apps.en";
import { accessLogEn } from "./access-log.en";
import { auditEn } from "./audit.en";
import { permissionsEn } from "./permissions.en";
import { projectsEn } from "./projects.en";
import { homeEn } from "./home.en";
import { tasksEn } from "./tasks.en";
import { teamsEn } from "./teams.en";
import { teamsScreenEn } from "./teams-screen.en";
import { orgsEn } from "./orgs.en";
import { adminEn } from "./admin.en";
import { botModelUsageEn } from "./bot-model-usage.en";
import { botPluginsEn } from "./bot-plugins.en";
import { botPortsEn } from "./bot-ports.en";
import { botScreenEn } from "./bot-screen.en";
import { connectionsEn } from "./connections.en";
import { mailDomainsEn } from "./mail-domains.en";
import { botMailEn } from "./bot-mail.en";
import { slackChannelsEn } from "./slack-channels.en";
import { slackLinkEn } from "./slack-link.en";
import { orgBotsEn } from "./org-bots.en";
import { modelRoutesEn } from "./model-routes.en";
import { consoleEn } from "./console.en";
import { controlEn } from "./control.en";
import { navigationEn } from "./navigation.en";
import { peopleEn } from "./people.en";
import { botProfileEn } from "./bot-profile.en";
import { chatEn } from "./chat.en";
import { coworkEn } from "./cowork.en";
import { productsEn } from "./products.en";
import { storeEn } from "./store.en";
import { registeredBotsEn } from "./registered-bots.en";
import { shellEn } from "./shell.en";
import { seatsEn } from "./seats.en";
import { skillsEn } from "./skills.en";
import { componentsEn } from "./components.en";

/** Every word of the console that is worded through the catalogue. */
export const en = {
  ...adminEn,
  ...peopleEn,
  ...consoleEn,
  ...controlEn,
  ...registeredBotsEn,
  ...seatsEn,
  ...skillsEn,
  ...componentsEn,
  ...prefsEn,
  ...botProfileEn,
  ...chatEn,
  ...coworkEn,
  ...productsEn,
  ...storeEn,
  ...shellEn,
  ...navigationEn,
  ...botPluginsEn,
  ...botPortsEn,
  ...botScreenEn,
  ...botModelUsageEn,
  ...connectionsEn,
  ...mailDomainsEn,
  ...botMailEn,
  ...slackChannelsEn,
  ...slackLinkEn,
  ...orgBotsEn,
  ...modelRoutesEn,
  ...orgsEn,
  ...tasksEn,
  ...teamsEn,
  ...teamsScreenEn,
  ...homeEn,
  ...projectsEn,
  ...permissionsEn,
  ...accessLogEn,
  ...auditEn,
  ...appsEn,
  ...botStatusEn,
  ...placesEn,
  ...settingsEn,
  ...agentPageEn,
} as const;

export type MessageKey = keyof typeof en;
