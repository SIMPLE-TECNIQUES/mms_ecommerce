import { Component, DestroyRef, effect, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule, NgForm } from '@angular/forms';
import { describeApiError } from './api-config';
import { AuthService } from './auth.service';
import { CheckoutDraft } from './checkout-details';
import { CheckoutFields } from './checkout-fields';
import { CommerceState } from './commerce-state.service';

@Component({
  selector: 'mms-account-checkout-profile',
  imports: [FormsModule, CheckoutFields],
  templateUrl: './account-checkout-profile.html',
})
export class AccountCheckoutProfile {
  private readonly auth = inject(AuthService);
  private readonly store = inject(CommerceState);
  private readonly destroyRef = inject(DestroyRef);

  readonly draft = signal(new CheckoutDraft());
  readonly hasProfile = signal(false);
  readonly loading = signal(true);
  readonly ready = signal(false);
  readonly saving = signal(false);
  readonly message = signal('');
  readonly error = signal('');

  constructor() {
    effect((onCleanup) => {
      const token = this.auth.token();
      this.draft.set(new CheckoutDraft(null, this.auth.user()?.name));
      this.ready.set(false);
      this.hasProfile.set(false);
      this.loading.set(!!token);
      this.error.set('');
      this.message.set('');
      if (!token) return;
      const request = this.store.checkoutProfile().subscribe({
        next: (profile) => {
          this.draft.set(new CheckoutDraft(profile, this.auth.user()?.name));
          this.hasProfile.set(!!profile);
          this.ready.set(true);
          this.loading.set(false);
        },
        error: (error: unknown) => {
          this.error.set(describeApiError(error, 'load your checkout details'));
          this.loading.set(false);
        },
      });
      onCleanup(() => request.unsubscribe());
    });
  }

  save(form: NgForm): void {
    this.error.set('');
    this.message.set('');
    if (this.saving()) return;
    if (form.invalid) {
      form.form.markAllAsTouched();
      this.error.set(
        'Complete the required checkout fields and check the mobile number and PIN code.',
      );
      return;
    }
    this.saving.set(true);
    const token = this.auth.token();
    this.store
      .saveCheckoutProfile(this.draft().toDetails())
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({
        next: (profile) => {
          this.saving.set(false);
          if (token !== this.auth.token()) return;
          this.draft.set(new CheckoutDraft(profile));
          this.hasProfile.set(true);
          this.message.set('Checkout details saved.');
        },
        error: (error: unknown) => {
          this.saving.set(false);
          if (token === this.auth.token())
            this.error.set(describeApiError(error, 'save your checkout details'));
        },
      });
  }

  remove(form: NgForm): void {
    if (this.saving()) return;
    this.error.set('');
    this.message.set('');
    this.saving.set(true);
    const token = this.auth.token();
    this.store
      .removeCheckoutProfile()
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({
        next: () => {
          this.saving.set(false);
          if (token !== this.auth.token()) return;
          form.resetForm();
          this.draft.set(new CheckoutDraft(null, this.auth.user()?.name));
          this.hasProfile.set(false);
          this.message.set('Saved checkout details removed.');
        },
        error: (error: unknown) => {
          this.saving.set(false);
          if (token === this.auth.token())
            this.error.set(describeApiError(error, 'remove your checkout details'));
        },
      });
  }
}
