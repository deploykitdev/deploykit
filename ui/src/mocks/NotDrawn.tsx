import { useParams } from "react-router";
import { AppIcon } from "../components/icons";
import { Placeholder } from "../pages/Placeholder";
import { useShellHeader } from "../pages/Shell";
import type { App } from "./data";
import { appHeader, usePaths } from "./routes";

export function NotDrawn({ app }: { app: App }) {
  const paths = usePaths();
  const { "*": rest = "" } = useParams();
  const tab = rest.split("/")[0];
  const label = tab[0].toUpperCase() + tab.slice(1);
  useShellHeader(appHeader(paths, app, label));
  return (
    <Placeholder title={label} documentTitle={[label, app.name]} icon={AppIcon} empty="Not drawn yet">
      {`${app.name}'s ${label.toLowerCase()} page has no design yet.`}
    </Placeholder>
  );
}
