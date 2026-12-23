import { createContext, useContext, useEffect, useState } from "react";
import { Navigate, Outlet, Link as RouterLink, useNavigate, useParams } from "react-router";
import { api, ApiError, toApiError, type MemberOrganization } from "../../api";
import { Alert } from "../../components/Alert";
import { Button, buttonClass } from "../../components/Button";
import { Card } from "../../components/Card";
import { useDocumentTitle } from "../../components/documentTitle";
import { EmptyState } from "../../components/EmptyState";
import { OrganizationIcon } from "../../components/icons";
import { t } from "../../lang";
import { useShell, useShellOrganization } from "../Shell";
import { CreateOrganization } from "./CreateOrganization";

type OrganizationValue = {
  organization: MemberOrganization;
  setOrganization: (organization: MemberOrganization) => void;
};

const OrganizationContext = createContext<OrganizationValue | null>(null);

export function useOrganization() {
  const value = useContext(OrganizationContext);
  if (!value) throw new Error("useOrganization is for pages under OrganizationLayout");
  return value;
}

export function OrganizationLayout() {
  const { organization: id = "" } = useParams();
  const navigate = useNavigate();
  const [loaded, setLoaded] = useState<{ id: string; organization?: MemberOrganization; error?: ApiError }>();
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    let cancelled = false;
    api
      .organization(id)
      .then((organization) => !cancelled && setLoaded({ id, organization }))
      .catch((err) => {
        if (cancelled) return;
        if (err instanceof ApiError && err.status === 401) {
          navigate("/login", { replace: true });
          return;
        }
        setLoaded({ id, error: toApiError(err) });
      });
    return () => {
      cancelled = true;
    };
  }, [id, attempt, navigate]);

  const forThisId = loaded?.id === id ? loaded : undefined;
  useShellOrganization(forThisId?.organization ?? null);

  if (forThisId?.error) {
    const invalidId = forThisId.error.status === 400;
    if (forThisId.error.status === 404 || invalidId) return <OrganizationNotFound />;
    return (
      <Alert
        status="error"
        title={t("Couldn't load the organization")}
        action={
          <Button size="sm" onClick={() => setAttempt((n) => n + 1)}>
            {t("Try again")}
          </Button>
        }
      >
        {forThisId.error.message}
      </Alert>
    );
  }
  if (!forThisId?.organization) return null;
  return (
    <OrganizationContext.Provider value={{ organization: forThisId.organization, setOrganization: (organization) => setLoaded({ id, organization }) }}>
      <Outlet />
    </OrganizationContext.Provider>
  );
}

function OrganizationNotFound() {
  useDocumentTitle(t("Organization not found"));
  return (
    <Card>
      <EmptyState
        icon={OrganizationIcon}
        title={t("Organization not found")}
        actions={
          <RouterLink to="/" className={buttonClass()}>
            {t("Go to your organizations")}
          </RouterLink>
        }
      >
        {t("It doesn't exist, or you aren't a member of it.")}
      </EmptyState>
    </Card>
  );
}

export function OrganizationHome() {
  const { homeOrganization } = useShell();
  if (homeOrganization) return <Navigate to={`/${homeOrganization.id}`} replace />;
  return <CreateOrganization />;
}
