import { ListPageSkeleton } from "../../../_components/page-skeletons";

/** Stands in for the Bots list while its several reads are in flight. */
export default function Loading() {
  return <ListPageSkeleton />;
}
