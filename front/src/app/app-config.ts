import { InjectionToken } from "@angular/core";
import { TokenOrigin } from "./modules/authentication/interfaces/jwt-token";

export enum Language {
  FR= 'fr',
  EN= 'en',
}

export const LANGUAGES = [
  { code: Language.FR, flag: '🇫🇷', label: "Français" },
  { code: Language.EN, flag: '🇬🇧', label: "English" }
];

export interface IOIDC_IDP {
  idp_hint?: string;
  title?: ITranslation;
  tooltip?: ITranslation;
}

export interface IInformation {
  name?: string;
  title: ITranslation;
  url?: string;
}

export interface ITranslation {
  [Language.FR]: string,
  [Language.EN]: string,
}

export interface IAppConfig {
  back_url: string;
  front_url: string;
  cas: {
    login_url: string;
    logout_url: string;
  };
  default_storage_backend?: string;
  deployment_enabled: boolean;
  save_student_work_enabled?: boolean;
  /** Shows the "cut internet access" checkbox. Set only where the Go API has an internal overlay. */
  no_internet_enabled?: boolean;
  auto_login?: TokenOrigin;
  oidc_idps?: Array<IOIDC_IDP>
  oidc_client_id?: string;
  oidc_authority?: string;
  oidc_scope?: string;
  support_email?: string;
  information?: Array<IInformation>;
  app_name?: string
  magic_link_expiration_in_minutes?: number,
  polling_interval_in_milliseconds?: number,
  start_response_timeout_in_seconds?: number
}

/**
 * How long a start request may go without any record of the environment before the panel gives up:
 * the 6 minute volume precreation cap in goapp plus 60 s. A bound, not a measured start duration.
 */
export const DEFAULT_START_RESPONSE_TIMEOUT_IN_SECONDS = 420;

// Without a positive value the course list polls the back with no pause (measured: about 250
// requests per second per open page), so a missing or invalid setting falls back to 30 s.
export const DEFAULT_POLLING_INTERVAL_IN_MILLISECONDS = 30000;

export function pollingIntervalOrDefault(value: unknown): number {
  const ms = typeof value === 'string' && value.trim() !== '' ? Number(value) : value;
  return typeof ms === 'number' && Number.isFinite(ms) && ms > 0
    ? ms
    : DEFAULT_POLLING_INTERVAL_IN_MILLISECONDS;
}

export const APP_CONFIG = new InjectionToken<IAppConfig>('config');

export function appConstantFactory(): IAppConfig {
  // @ts-ignore
  const appConstants: IAppConfig = window['MY_DOCKER_APP_CONSTANTS'] || {};
  return {
    back_url: appConstants.back_url,
    front_url: appConstants.front_url,
    cas: {
      login_url: appConstants.cas?.login_url,
      logout_url: appConstants.cas?.logout_url,
    },
    default_storage_backend: appConstants.default_storage_backend,
    deployment_enabled: appConstants.deployment_enabled,
    save_student_work_enabled: appConstants.save_student_work_enabled,
    no_internet_enabled: appConstants.no_internet_enabled,
    auto_login: appConstants.auto_login,
    oidc_idps: appConstants.oidc_idps,
    oidc_client_id: appConstants.oidc_client_id,
    oidc_authority: appConstants.oidc_authority,
    oidc_scope: appConstants.oidc_scope,
    support_email: appConstants.support_email,
    information: appConstants.information,
    app_name: appConstants.app_name,
    magic_link_expiration_in_minutes: appConstants.magic_link_expiration_in_minutes,
    polling_interval_in_milliseconds: pollingIntervalOrDefault(appConstants.polling_interval_in_milliseconds),
    start_response_timeout_in_seconds: appConstants.start_response_timeout_in_seconds
      ?? DEFAULT_START_RESPONSE_TIMEOUT_IN_SECONDS
  };
}
