import { createContext, useContext, useState, type FormEvent, type ReactNode } from "react";
import { Outlet, useLocation, useNavigate } from "react-router";
import { ApiError } from "../../api";
import { Alert } from "../../components/Alert";
import { PageHeader } from "../../components/PageHeader";
import { SectionNavPage } from "../../components/SectionNav";
import { t } from "../../lang";
import { accountOrder, accountSections, type AccountKey } from "./sections";

// Whether an AccountLayout above already shows the section list.
const ListedContext = createContext(false);

function AccountNav({ current, children }: { current: string; children: ReactNode }) {
  const sections = accountSections();
  return (
    <SectionNavPage
      aria-label={t("Account")}
      current={current}
      sections={accountOrder.map((key) => ({ label: sections[key].title, to: sections[key].path, icon: sections[key].icon }))}
    >
      {children}
    </SectionNavPage>
  );
}

/**
 * The list stays mounted while the page changes, so its fill slides to the new
 * section.
 */
export function AccountLayout() {
  const { pathname } = useLocation();
  return (
    <ListedContext.Provider value={true}>
      <AccountNav current={pathname.replace(/\/+$/, "")}>
        <Outlet />
      </AccountNav>
    </ListedContext.Provider>
  );
}

/**
 * Under AccountLayout the section list is the layout's; alone, as on a design
 * screen, the page draws the list itself.
 */
export function AccountPage({ section, facts, actions, children }: { section: AccountKey; facts?: ReactNode[]; actions?: ReactNode; children: ReactNode }) {
  const listed = useContext(ListedContext);
  const s = accountSections()[section];
  const page = (
    <>
      <PageHeader title={s.title} documentTitle={[s.title, t("Account")]} facts={facts} actions={actions} />
      <div className="mt-6 flex flex-col gap-6">{children}</div>
    </>
  );
  return listed ? page : <AccountNav current={s.path}>{page}</AccountNav>;
}

export type FormState<E> = {
  error?: ApiError | null;
  errors?: E;
  pending?: boolean;
  onSubmit?: (event: FormEvent<HTMLFormElement>) => void;
};

export function FormAlert({ error }: { error: ApiError | null }) {
  return error && <Alert status={error.status === 429 ? "warning" : "error"} title={error.message} />;
}

/**
 * send gets the form's values and element, and says what succeeded; a refusal
 * stays in the form's state.
 */
export function useAccountForm<E extends Record<string, string | undefined>>(
  check: (form: FormData) => E,
  send: (form: FormData, element: HTMLFormElement) => Promise<void>,
): FormState<E> {
  const navigate = useNavigate();
  const [error, setError] = useState<ApiError | null>(null);
  const [errors, setErrors] = useState<E | undefined>();
  const [pending, setPending] = useState(false);

  async function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (pending) return;
    const element = event.currentTarget;
    const form = new FormData(element);
    const wrong = check(form);
    setErrors(wrong);
    setError(null);
    if (Object.values(wrong).some(Boolean)) return;
    setPending(true);
    try {
      await send(form, element);
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        navigate("/login", { replace: true });
        return;
      }
      setError(err instanceof ApiError ? err : new ApiError(0, t("Something went wrong. Try again.")));
    } finally {
      setPending(false);
    }
  }

  return { error, errors, pending, onSubmit };
}

export function setValue(form: HTMLFormElement, name: string, value: string) {
  const field = form.elements.namedItem(name);
  if (field instanceof HTMLInputElement) field.value = value;
}
