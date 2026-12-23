import { useParams } from "react-router";
import { AppIcon } from "../components/icons";
import { Placeholder } from "../pages/Placeholder";
import { useShellHeader } from "../pages/Shell";
import { apps } from "./data";
import { appHeader, usePaths } from "./routes";

export function NotDrawn() {
  const paths = usePaths();
  const { slug = "", "*": rest = "" } = useParams();
  const app = apps.find((a) => a.slug === slug);
  const tab = rest.split("/")[0];
  const label = tab ? tab[0].toUpperCase() + tab.slice(1) : "Overview";
  useShellHeader(app ? appHeader(paths, app, label) : null);
  return (
    <Placeholder title={app ? label : "App not found"} documentTitle={app ? [label, app.name] : undefined} icon={AppIcon} empty="Not drawn yet">
      {app ? `${app.name}'s ${label.toLowerCase()} page has no design yet.` : "No mocked app has that address."}
    </Placeholder>
  );
}
