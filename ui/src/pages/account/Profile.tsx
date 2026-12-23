import { useEffect, useId, useRef, useState, type RefObject } from "react";
import { useNavigate } from "react-router";
import { api, ApiError, formErrors, type User } from "../../api";
import { Avatar } from "../../components/Avatar";
import { Button } from "../../components/Button";
import { Card, CardFooter } from "../../components/Card";
import { cx } from "../../components/cx";
import { Field, useFieldControl } from "../../components/Field";
import { FormSection } from "../../components/FormSection";
import { ErrorIcon, UploadIcon } from "../../components/icons";
import { Input } from "../../components/Input";
import { useToast } from "../../components/Toast";
import { t } from "../../lang";
import { useShell } from "../Shell";
import { AccountPage, FormAlert, setValue, useAccountForm, type FormState } from "./AccountPage";
import { avatarHint, avatarTypes, checkAvatar, checkEmail, checkName, type AvatarErrors, type EmailErrors, type NameErrors } from "./checks";
import type { Crop } from "./crop";
import { CropDialog, decodePicture, exportCrop, releasePicture, type CropPicture, type CropState } from "./CropDialog";

export type PictureState = {
  error?: ApiError | null;
  errors?: AvatarErrors;
  uploading?: boolean;
  removing?: boolean;
  crop?: CropState;
  onUpload?: (file: File) => void;
  onRemove?: () => void;
};

export type ProfileViewProps = {
  user: User;
  picture?: PictureState;
  name?: FormState<NameErrors>;
  email?: FormState<EmailErrors>;
};

/**
 * The name and address are two forms, since they are two requests and only the
 * address needs the session confirmed.
 */
export function ProfileView({ user, picture = {}, name = {}, email = {} }: ProfileViewProps) {
  // A refusal of a crop shows in its dialog, which stays open.
  const pictureErrors = formErrors(picture.crop ? null : picture.error, ["avatar"]);
  const has = Boolean(user.avatarUrl);
  const upload = useRef<HTMLButtonElement>(null);
  const nameErrors = formErrors(name.error, ["name"]);
  const emailErrors = formErrors(email.error, ["email"]);
  return (
    <AccountPage section="profile" facts={[user.email]}>
      {picture.crop && (
        <CropDialog
          crop={picture.crop}
          actionLabel={picture.uploading ? (has ? t("Replacing picture") : t("Uploading picture")) : has ? t("Replace picture") : t("Upload picture")}
          busy={picture.uploading}
          error={picture.error}
          finalFocus={upload}
        />
      )}
      <Card>
        <form onSubmit={name.onSubmit} noValidate>
          <FormSection title={t("You")} description={t("How the people in your organizations see you.")}>
            <FormAlert error={pictureErrors.alert} />
            <FormAlert error={nameErrors.alert} />
            <Field label={t("Picture")}>
              <PictureControl user={user} picture={picture} error={picture.errors?.avatar ?? pictureErrors.fields.avatar} upload={upload} />
            </Field>
            <Field label={t("Name")} error={name.errors?.name ?? nameErrors.fields.name}>
              <Input name="name" defaultValue={user.name} autoComplete="name" className="max-w-sm" />
            </Field>
          </FormSection>
          <CardFooter>
            <Button type="submit" variant="primary" busy={name.pending} busyLabel={t("Saving")}>
              {t("Save")}
            </Button>
          </CardFooter>
        </form>
      </Card>
      <Card>
        <form onSubmit={email.onSubmit} noValidate>
          <FormSection title={t("Email")} description={t("The address you log in with.")}>
            <FormAlert error={emailErrors.alert} />
            <Field label={t("Email address")} error={email.errors?.email ?? emailErrors.fields.email}>
              <Input name="email" type="email" defaultValue={user.email} autoComplete="email" className="max-w-sm" />
            </Field>
          </FormSection>
          <CardFooter>
            <Button type="submit" busy={email.pending} busyLabel={t("Updating email")}>
              {t("Update email")}
            </Button>
          </CardFooter>
        </form>
      </Card>
    </AccountPage>
  );
}

function PictureControl({ user, picture, error, upload }: { user: User; picture: PictureState; error?: string; upload: RefObject<HTMLButtonElement | null> }) {
  const input = useRef<HTMLInputElement>(null);
  const messageId = useId();
  const field = useFieldControl();
  const has = Boolean(user.avatarUrl);
  return (
    <div className="flex items-center gap-4">
      <Avatar name={user.name} src={user.avatarUrl} size={64} />
      <div className="flex min-w-0 flex-col gap-1.5">
        <div className="flex flex-wrap gap-2">
          <Button
            ref={upload}
            // The Field's label points at this button, the control it names.
            id={field?.id}
            icon={UploadIcon}
            busy={picture.uploading}
            busyLabel={has ? t("Replacing picture") : t("Uploading picture")}
            aria-describedby={messageId}
            // Not while removing: the two would race.
            onClick={() => !picture.removing && input.current?.click()}
          >
            {has ? t("Replace picture") : t("Upload picture")}
          </Button>
          {has && (
            <Button variant="ghost" aria-label={t("Remove picture")} busy={picture.removing} busyLabel={t("Removing")} onClick={picture.onRemove}>
              {t("Remove")}
            </Button>
          )}
        </div>
        {/* Polite, so a refusal is read out once the file picker has closed. */}
        <p id={messageId} aria-live="polite" className={cx("flex items-start gap-1 text-xs", error ? "text-error" : "text-muted")}>
          {error && <ErrorIcon aria-hidden className="mt-px size-3.5 shrink-0" />}
          <span>{error ?? avatarHint()}</span>
        </p>
      </div>
      {/* The button above stands for it, to the keyboard and screen readers. */}
      <input
        ref={input}
        type="file"
        accept={avatarTypes.join(",")}
        hidden
        onChange={(e) => {
          const file = e.currentTarget.files?.[0];
          // Emptied, so choosing the same file again uploads it again.
          e.currentTarget.value = "";
          if (file) picture.onUpload?.(file);
        }}
      />
    </div>
  );
}

type Cropping = { picture: CropPicture; file: File };

/**
 * A picture that isn't square is cropped first, in a dialog; one the browser
 * can't decode goes as chosen, for the server to answer.
 */
function usePicture(): PictureState {
  const { setUser } = useShell();
  const toast = useToast();
  const navigate = useNavigate();
  const [error, setError] = useState<ApiError | null>(null);
  const [errors, setErrors] = useState<AvatarErrors>();
  const [pending, setPending] = useState<"upload" | "remove" | null>(null);
  const [cropping, setCropping] = useState<Cropping | null>(null);

  // A decoded photo can hold hundreds of megabytes: free it once its dialog closes.
  useEffect(() => {
    if (!cropping) return;
    return () => releasePicture(cropping.picture);
  }, [cropping]);

  // run says whether send succeeded.
  async function run(kind: "upload" | "remove", send: () => Promise<User>, done: string) {
    setPending(kind);
    try {
      setUser(await send());
      toast.add({ title: done });
      return true;
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        navigate("/login", { replace: true });
        return false;
      }
      setError(err instanceof ApiError ? err : new ApiError(0, t("Something went wrong. Try again.")));
      return false;
    } finally {
      setPending(null);
    }
  }

  return {
    error,
    errors,
    uploading: pending === "upload",
    removing: pending === "remove",
    crop: cropping
      ? {
          picture: cropping.picture,
          onConfirm: (crop: Crop) => {
            if (pending) return;
            setError(null);
            setPending("upload");
            const { picture, file } = cropping;
            run("upload", async () => api.setAvatar((await exportCrop(picture, crop, file.type)) ?? file), t("Picture saved")).then(
              (sent) => sent && setCropping(null),
            );
          },
          onCancel: () => {
            if (pending) return;
            setError(null);
            setCropping(null);
          },
        }
      : undefined,
    async onUpload(file) {
      if (pending) return;
      const wrong = checkAvatar(file);
      setErrors(wrong);
      setError(null);
      if (wrong.avatar) return;
      // Busy while it decodes, which takes a moment for a large photo.
      setPending("upload");
      const picture = await decodePicture(file);
      if (picture && picture.width !== picture.height) {
        setPending(null);
        setCropping({ picture, file });
        return;
      }
      if (picture) releasePicture(picture);
      run("upload", () => api.setAvatar(file), t("Picture saved"));
    },
    onRemove() {
      if (pending) return;
      setErrors(undefined);
      setError(null);
      run("remove", api.removeAvatar, t("Picture removed"));
    },
  };
}

export function Profile() {
  const { user, setUser } = useShell();
  const toast = useToast();
  const picture = usePicture();

  const name = useAccountForm(
    (form) => checkName(String(form.get("name"))),
    async (form, element) => {
      const changed = await api.updateUser(String(form.get("name")).trim());
      setUser(changed);
      setValue(element, "name", changed.name);
      toast.add({ title: t("Name saved") });
    },
  );

  const email = useAccountForm(
    (form) => checkEmail(String(form.get("email"))),
    async (form, element) => {
      const changed = await api.changeEmail(String(form.get("email")).trim());
      setUser(changed);
      setValue(element, "email", changed.email);
      // Saving the same address again is no news, but no error either.
      toast.add({ title: t("Email address saved"), description: changed.email !== user.email ? t("You log in with it from now on.") : undefined });
    },
  );

  return <ProfileView user={user} picture={picture} name={name} email={email} />;
}
