import { HttpClient, HttpHeaders } from '@angular/common/http';
import { DOCUMENT } from '@angular/common';
import { Injectable, computed, inject, signal } from '@angular/core';
import { API_BASE_URL } from './api-config';
import { browserLocal, browserSession } from './platform';
const AUTH_USER_KEY = 'mms-auth-user';
const AUTH_TOKEN_KEY = 'mms-auth-token';

export interface AuthUser {
  id?: number;
  name: string;
  email: string;
  provider: 'local' | 'google';
  role?: 'customer' | 'staff' | 'admin';
}

export interface LoginPayload {
  name: string;
  email: string;
  provider: 'local' | 'google';
  idToken?: string;
}

interface LoginResult {
  user: AuthUser;
  token: string;
}

interface GoogleCredentialResponse {
  credential: string;
}

interface GoogleProfile {
  name?: string;
  email?: string;
}

declare global {
  interface Window {
    google?: {
      accounts: {
        id: {
          initialize(config: {
            client_id: string;
            callback: (response: GoogleCredentialResponse) => void;
            ux_mode: 'popup';
            use_fedcm_for_button: boolean;
          }): void;
          renderButton(
            parent: HTMLElement,
            options: { type: 'standard'; size: 'large'; text: 'continue_with' },
          ): void;
        };
      };
    };
  }
}

@Injectable({ providedIn: 'root' })
export class AuthService {
  private readonly http = inject(HttpClient);
  private readonly api = inject(API_BASE_URL);
  private readonly document = inject(DOCUMENT);
  readonly user = signal<AuthUser | undefined>(this.savedUser());
  readonly token = signal<string | undefined>(browserLocal.getItem(AUTH_TOKEN_KEY) || undefined);
  private verifiedGoogle = signal(false);
  constructor() {
    // Retire the old development credential even in browsers that saved it earlier.
    browserLocal.removeItem('mms-admin-token');
    this.document.defaultView?.addEventListener('storage', event => {
      if ((event.key === AUTH_TOKEN_KEY || event.key === null) && (browserLocal.getItem(AUTH_TOKEN_KEY) || undefined) !== this.token()) {
        this.verifiedGoogle.set(false);
        this.document.defaultView?.location.reload();
      }
    });
  }
  readonly isLoggedIn = computed(() => Boolean(this.user()));
  /** Staff/admin access is only granted by the backend to verified Google sessions. */
  readonly isStaff = computed(() => {
    const user = this.user();
    return Boolean(
      this.verifiedGoogle() && user && (user.role === 'staff' || user.role === 'admin'),
    );
  });
  readonly isAdmin = computed(() => this.isStaff() && this.user()?.role === 'admin');
  readonly googleReady = signal(false);
  readonly googleError = signal('');
  private googleScriptLoading: Promise<void> | undefined;
  private initializedGoogleClientId = '';

  login(payload: LoginPayload) {
    return this.http.post<LoginResult>(`${this.api}/api/auth/login`, payload);
  }

  async renderGoogleButton(
    host: HTMLElement,
    onCredential: (payload: LoginPayload) => void,
  ): Promise<void> {
    this.googleReady.set(false);
    this.googleError.set('');
    const clientId = this.googleClientId();
    if (!clientId) {
      this.googleError.set('Google login needs a client ID before it can be used.');
      return;
    }

    try {
      await this.loadGoogleScript();
      if (!host.isConnected) {
        return;
      }
      const googleIdentity = window.google?.accounts.id;
      if (!googleIdentity) {
        throw new Error('Google Identity Services is unavailable.');
      }
      if (this.initializedGoogleClientId !== clientId) {
        googleIdentity.initialize({
          client_id: clientId,
          ux_mode: 'popup',
          use_fedcm_for_button: false,
          callback: (response) => {
            const profile = this.decodeGoogleCredential(response.credential);
            if (!profile.email) {
              this.googleError.set('Google did not return an email address.');
              return;
            }
            onCredential({
              name: profile.name || profile.email,
              email: profile.email,
              provider: 'google',
              idToken: response.credential,
            });
          },
        });
        this.initializedGoogleClientId = clientId;
      }
      googleIdentity.renderButton(host, { type: 'standard', size: 'large', text: 'continue_with' });
      this.googleReady.set(true);
    } catch {
      if (host.isConnected) {
        this.googleError.set('Google login could not be loaded. Check network access and client ID setup.');
      }
    }
  }

  applyLogin(result: LoginResult): void {
    this.verifiedGoogle.set(false);
    this.user.set(result.user);
    this.token.set(result.token);
    browserLocal.setItem(AUTH_USER_KEY, JSON.stringify(result.user));
    browserLocal.setItem(AUTH_TOKEN_KEY, result.token);
    browserSession.setItem('mms-login-name', result.user.name);
    browserSession.setItem('mms-login-email', result.user.email);
    browserSession.setItem('mms-login-popup-seen', 'true');
    this.refreshSession();
  }

  applyOfflineLogin(payload: LoginPayload): void {
    this.applyLogin({
      token: `offline-${Date.now()}`,
      user: {
        name: payload.name,
        email: payload.email,
        provider: payload.provider,
      },
    });
  }

  /**
   * Re-reads the signed-in user (including role) from the backend. An expired or revoked
   * session signs the browser out; network errors keep the saved profile.
   */
  refreshSession(): void {
    const requestedToken = this.token();
    this.verifiedGoogle.set(false);
    const headers = this.authHeaders();
    if (!headers['Authorization']) {
      return;
    }

    this.http
      .get<{ user: AuthUser; sessionProvider: string }>(`${this.api}/api/auth/me`, { headers: new HttpHeaders(headers) })
      .subscribe({
        next: ({ user,sessionProvider }) => {
          if (requestedToken !== this.token()) return;
          this.verifiedGoogle.set(sessionProvider === 'google');
          this.user.set(user);
          browserLocal.setItem(AUTH_USER_KEY, JSON.stringify(user));
        },
        error: (error: { status?: number }) => {
          if (requestedToken === this.token() && error.status === 401) {
            this.clearLocalSession();
          }
        },
      });
  }

  /** Bearer header for the current server session (offline placeholder tokens are never sent). */
  authHeaders(): Record<string, string> {
    const token = this.token();
    return token && !token.startsWith('offline-') ? { Authorization: `Bearer ${token}` } : {};
  }

  logout(): void {
    const headers = this.authHeaders();
    if (headers['Authorization']) {
      // Revoke the server session; local sign-out happens regardless of the result.
      this.http
        .post(`${this.api}/api/auth/logout`, null, { headers: new HttpHeaders(headers) })
        .subscribe({ error: () => undefined });
    }

    this.clearLocalSession();
  }

  private clearLocalSession(): void {
    this.verifiedGoogle.set(false);
    this.user.set(undefined);
    this.token.set(undefined);
    browserLocal.removeItem(AUTH_USER_KEY);
    browserLocal.removeItem(AUTH_TOKEN_KEY);
    browserSession.removeItem('mms-login-name');
    browserSession.removeItem('mms-login-email');
  }

  private savedUser(): AuthUser | undefined {
    const raw = browserLocal.getItem(AUTH_USER_KEY);
    if (!raw) {
      return undefined;
    }

    try {
      return JSON.parse(raw) as AuthUser;
    } catch {
      browserLocal.removeItem(AUTH_USER_KEY);
      return undefined;
    }
  }

  private googleClientId(): string {
    const configured = this.document
      .querySelector<HTMLMetaElement>('meta[name="google-signin-client_id"]')
      ?.content.trim();

    return configured || browserLocal.getItem('mms-google-client-id') || '';
  }

  private loadGoogleScript(): Promise<void> {
    if (window.google?.accounts?.id) {
      return Promise.resolve();
    }
    if (this.googleScriptLoading) {
      return this.googleScriptLoading;
    }

    this.googleScriptLoading = new Promise((resolve, reject) => {
      const existing = this.document.querySelector<HTMLScriptElement>(
        'script[src="https://accounts.google.com/gsi/client"]',
      );
      const script = existing ?? this.document.createElement('script');
      script.addEventListener('load', () => resolve(), { once: true });
      script.addEventListener(
        'error',
        () => {
          this.googleScriptLoading = undefined;
          script.remove();
          reject(new Error('Google Identity Services failed to load.'));
        },
        { once: true },
      );
      if (!existing) {
        script.src = 'https://accounts.google.com/gsi/client';
        script.async = true;
        this.document.head.appendChild(script);
      }
    });

    return this.googleScriptLoading;
  }

  private decodeGoogleCredential(credential: string): GoogleProfile {
    const payload = credential.split('.')[1];
    if (!payload) {
      return {};
    }

    try {
      const normalized = payload.replace(/-/g, '+').replace(/_/g, '/');
      const json = decodeURIComponent(
        atob(normalized)
          .split('')
          .map((char) => `%${char.charCodeAt(0).toString(16).padStart(2, '0')}`)
          .join(''),
      );

      return JSON.parse(json) as GoogleProfile;
    } catch {
      return {};
    }
  }
}
