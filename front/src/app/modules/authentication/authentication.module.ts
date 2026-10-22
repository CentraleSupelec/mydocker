import { APP_INITIALIZER, NgModule } from '@angular/core';
import { CommonModule } from '@angular/common';
import { SignInComponent } from "./components/sign-in/sign-in.component";
import { MatButtonModule } from "@angular/material/button";
import { AuthGuard } from "./services/auth.guard";
import { NgxPermissionsModule } from "ngx-permissions";
import { HTTP_INTERCEPTORS, HttpClientModule } from "@angular/common/http";
import { LoginAcceptComponent } from './components/login-accept/login-accept.component';
import { TokenService } from "./services/token.service";
import { AddTokenInterceptor } from "./services/add-token.interceptor";
import { ForbiddenUnauthorizedInterceptor } from "./services/forbidden-unauthorized.interceptor";
import { MatProgressSpinnerModule } from "@angular/material/progress-spinner";
import { AutologinGuard } from './services/autologin.guard';
import { UtilsModule } from "../utils/utils.module";
import { AuthModule, LogLevel, StsConfigLoader, StsConfigStaticLoader } from "angular-auth-oidc-client";
import { APP_CONFIG, IAppConfig } from "../../app-config";
import { MatTooltipModule } from "@angular/material/tooltip";
import { FormsModule, ReactiveFormsModule } from "@angular/forms";
import { MatCardModule } from "@angular/material/card";
import { MatIconModule } from "@angular/material/icon";

import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { LoginGuard } from './services/login.guard';
import { MatMenuModule } from '@angular/material/menu';
import { TranslateModule } from '@ngx-translate/core';

const loadPermissionsOnStartupAppInitializerFactory = (tokenService: TokenService) =>
  function(): Promise<any> {
    return tokenService.signInFromStorage()
      .toPromise();
  };

const generateAuthConfiguration = (appConfig: IAppConfig) => {
  return new StsConfigStaticLoader({
    authority: appConfig.oidc_authority,
    redirectUrl: `${window.location.origin}/loginAccept`,
    postLogoutRedirectUri: `${window.location.origin}/login?preventAutoSignIn=true`,
    clientId: appConfig.oidc_client_id,
    scope: appConfig.oidc_scope,
    responseType: 'code',
    silentRenew: false,
    logLevel: LogLevel.Warn,
    triggerAuthorizationResultEvent: true,
  });
}


@NgModule({
  declarations: [
    SignInComponent,
    LoginAcceptComponent,
  ],
  imports: [
    CommonModule,
    MatButtonModule,
    MatProgressSpinnerModule,
    NgxPermissionsModule,
    HttpClientModule,
    UtilsModule,
    FormsModule,
    MatFormFieldModule,
    MatInputModule,
    ReactiveFormsModule,
    MatCardModule,
    MatIconModule,
    MatMenuModule,
    AuthModule.forRoot({
      loader: {
        provide: StsConfigLoader,
        useFactory: generateAuthConfiguration,
        deps: [APP_CONFIG],
      },
    }),
    MatTooltipModule,
    TranslateModule
  ],
  providers: [
    AuthGuard,
    AutologinGuard,
    LoginGuard,
    {
      provide: APP_INITIALIZER,
      useFactory: loadPermissionsOnStartupAppInitializerFactory,
      deps: [TokenService],
      multi: true,
    },
    {
      provide: HTTP_INTERCEPTORS,
      useClass: AddTokenInterceptor,
      multi: true,
    },
    {
      provide: HTTP_INTERCEPTORS,
      useClass: ForbiddenUnauthorizedInterceptor,
      multi: true,
    },
  ]
})
export class AuthenticationModule {}
