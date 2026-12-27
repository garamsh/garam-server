import { UnlessUnwritten } from "../../../../_components/cowork/closed-page";
import { Refused } from "../../../../_components/loss";
import { NotFoundBlock } from "../../../../_components/not-found-block";

/**
 * A page the reader may no longer read answers as one that is not there
 * (ADR-0011), and still hands back what they wrote on it and never kept.
 */
export default function CoworkPageNotFound() {
  return (
    <>
      <Refused />
      <UnlessUnwritten>
        <NotFoundBlock />
      </UnlessUnwritten>
    </>
  );
}
