import {
  Component,
  ElementRef,
  OnDestroy,
  OnInit,
  ViewEncapsulation,
  effect,
  inject,
  signal,
  viewChild,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
import { describeApiError } from './api-config';
import { AuthService, LoginPayload } from './auth.service';
import { CommerceState } from './commerce-state.service';
import { browserSession, IS_BROWSER } from './platform';
import { SeoService } from './seo.service';

@Component({
  host: {
    '(document:click)': 'outsideProfile($event)',
    '(document:keydown.escape)': 'closeProfile()',
  },
  encapsulation: ViewEncapsulation.None,
  imports: [FormsModule, RouterLink, RouterLinkActive, RouterOutlet],
  selector: 'app-root',
  styleUrl: './app.css',
  templateUrl: './app.html',
})
export class App implements OnInit, OnDestroy {
  readonly auth = inject(AuthService);
  readonly store = inject(CommerceState);
  private readonly router = inject(Router);
  get ownerWorkspace(){return /^\/(owner|business)(?:[?#]|$)/.test(this.router.url)}
  private readonly seo = inject(SeoService);
  readonly menuOpen = signal(false);
  readonly loginOpen = signal(false);
  readonly profileOpen = signal(false);
  readonly loginName = signal('');
  readonly loginEmail = signal('');
  readonly profileName = signal('User');
  private loginTimer: ReturnType<typeof setTimeout> | undefined;
  private readonly googleButtonHost = viewChild<ElementRef<HTMLElement>>('googleButton');

  constructor() {
    effect(() => {
      const host = this.googleButtonHost();
      if (IS_BROWSER && host) {
        void this.auth.renderGoogleButton(host.nativeElement, (payload) =>
          this.completeGoogleLogin(payload),
        );
      }
    });
  }

  ngOnInit(): void {
    this.seo.watchRouteChanges();
    if (!IS_BROWSER) {
      // Prerendering at build time has no visitor session or login prompt.
      return;
    }
    this.auth.refreshSession();

    const savedName = browserSession.getItem('mms-login-name');
    if (savedName) {
      this.profileName.set(savedName);
    }

    if (browserSession.getItem('mms-login-popup-seen') === 'true') {
      return;
    }

    this.loginTimer = setTimeout(() => {
      this.loginOpen.set(true);
    }, 20000);
  }

  ngOnDestroy(): void {
    if (this.loginTimer) {
      clearTimeout(this.loginTimer);
    }
  }

  closeMenu(): void {
    this.menuOpen.set(false);
  }

  submitSearch(query: string): void {
    this.store.searchTerm.set(query.trim());
    this.closeMenu();
    this.profileOpen.set(false);
    void this.router.navigate(['/']);
  }

  toggleMenu(): void {
    this.menuOpen.update((open) => !open);
    this.profileOpen.set(false);
  }

  private profileMenu = viewChild<ElementRef<HTMLElement>>('profileMenu');
  outsideProfile(event: Event) {
    if (this.profileOpen() && !this.profileMenu()?.nativeElement.contains(event.target as Node)) this.profileOpen.set(false);
  }
  closeProfile() {
    if (!this.profileOpen()) return;
    this.profileOpen.set(false);
    this.profileMenu()?.nativeElement.querySelector('button')?.focus();
  }
  toggleProfile(): void {
    this.profileOpen.update((open) => !open);
    this.menuOpen.set(false);
  }

  openLogin(): void {
    this.profileOpen.set(false);
    this.loginOpen.set(true);
  }

  logout(): void {
    this.auth.logout();
    this.profileOpen.set(false);
    this.profileName.set('User');
  }

  closeLogin(): void {
    browserSession.setItem('mms-login-popup-seen', 'true');
    this.loginOpen.set(false);
  }

  submitLogin(): void {
    const payload = {
      name: this.loginName(),
      email: this.loginEmail(),
      provider: 'local' as const,
    };

    this.auth.login(payload).subscribe({
      next: (result) => {
        this.auth.applyLogin(result);
        this.profileName.set(result.user.name || 'User');
        this.closeLogin();
      },
      error: () => {
        this.auth.applyOfflineLogin(payload);
        this.profileName.set(payload.name || 'User');
        this.closeLogin();
      },
    });
  }

  private completeGoogleLogin(payload: LoginPayload): void {
    if (!this.loginOpen()) {
      return;
    }
    this.auth.login(payload).subscribe({
      next: (result) => {
        this.auth.applyLogin(result);
        this.profileName.set(result.user.name || 'User');
        this.closeLogin();
      },
      error: (error: unknown) => {
        this.auth.googleError.set(describeApiError(error, 'sign in with Google'));
      },
    });
  }
}
