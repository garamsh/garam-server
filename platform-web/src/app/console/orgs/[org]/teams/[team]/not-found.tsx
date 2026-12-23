import { NotFoundBlock } from "../../../../_components/not-found-block";

/**
 * A team that isn't there. It is answered in the team's own place
 * under the Teams screen, which steps aside for it: an answer raised
 * above that place would never be drawn.
 */
export default function TeamNotFound() {
  return <NotFoundBlock />;
}
