import { useEffect, useState } from "react";
import { onDevBuild } from "./api";

export function DevBuildBanner() {
  const [failed, setFailed] = useState(false);
  useEffect(() => onDevBuild(setFailed), []);
  if (!failed) {
    return null;
  }
  return (
    <div role="status" className="fixed inset-x-0 bottom-0 z-50 bg-amber-100 px-4 py-2 text-center text-sm text-amber-900">
      The latest Go code doesn't build, so the API is running the previous build. See the dev terminal.
    </div>
  );
}
