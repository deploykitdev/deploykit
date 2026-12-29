import { useState } from "react";
import { useNavigate } from "react-router";
import { IconButton } from "../../components/Button";
import { Dialog } from "../../components/Dialog";
import { MoreIcon } from "../../components/icons";
import { Menu, MenuItem, MenuPopup, MenuTrigger } from "../../components/Menu";
import { useToast } from "../../components/Toast";
import { usePaths } from "../routes";
import { gitHubPaths } from "./paths";

export function DisconnectMenu({
  account,
  installed,
  apps = 0,
  inRow = false,
  asking: startsAsking = false,
}: {
  account: string;
  installed: boolean;
  apps?: number;
  inRow?: boolean;
  asking?: boolean;
}) {
  const { settings } = usePaths();
  const navigate = useNavigate();
  const toast = useToast();
  const [asking, setAsking] = useState(startsAsking);
  return (
    <>
      <Menu>
        <MenuTrigger render={<IconButton icon={MoreIcon} label={`Actions for ${account}`} {...(inRow ? { size: "sm" } : { variant: "secondary" })} />} />
        <MenuPopup align="end">
          <MenuItem destructive onClick={() => setAsking(true)}>
            Disconnect
          </MenuItem>
        </MenuPopup>
      </Menu>
      <Dialog
        open={asking}
        onOpenChange={(open) => !open && setAsking(false)}
        title={`Disconnect ${account}?`}
        description={
          <>
            {apps > 0 && `${apps} apps deploy from it. They keep running, but nothing new deploys. `}
            {installed ? "deploykit uninstalls its GitHub app and deletes the key." : "deploykit deletes the GitHub app's key."} The GitHub app stays listed on GitHub until
            you delete it there.
          </>
        }
        actionLabel="Disconnect"
        onAction={() => {
          setAsking(false);
          toast.add({ title: `${account} disconnected` });
          navigate(`${settings}/${gitHubPaths.hosts}`);
        }}
      />
    </>
  );
}
