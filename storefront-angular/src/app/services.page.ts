import { Component, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Category, CommerceState } from './commerce-state.service';
import { describeApiError } from './api-config';

@Component({
  imports: [FormsModule],
  templateUrl: './services.page.html',
})
export class ServicesPage {
  readonly store = inject(CommerceState);

  selectedCategory: Category = 'laptops';
  selectedService = this.store.serviceGroups[0].services[0].title;
  name = '';
  email = '';
  phone = '';
  productModel = '';
  preferredMode = 'store_visit';
  customService = '';
  query = '';
  // Signals, because the app runs without zone.js (plain fields set in HTTP callbacks would not
  // refresh the page).
  readonly submitting = signal(false);
  readonly serviceMessage = signal('');
  readonly serviceError = signal('');

  get selectedGroup() {
    return (
      this.store.serviceGroups.find((group) => group.category === this.selectedCategory) ??
      this.store.serviceGroups[0]
    );
  }

  get selectedServiceDetail() {
    return this.selectedGroup.services.find((service) => service.title === this.selectedService);
  }

  selectCategory(category: Category): void {
    this.selectedCategory = category;
    this.selectedService = this.selectedGroup.services[0]?.title || '';
  }

  submitQuery(): void {
    this.serviceMessage.set('');
    this.serviceError.set('');
    this.submitting.set(true);

    this.store
      .createServiceRequest({
        customerName: this.name,
        customerEmail: this.email,
        categoryId: this.selectedCategory,
        issueSummary: [
          `Service: ${this.selectedService}`,
          `Product/model: ${this.productModel || 'Not specified'}`,
          `Preferred support: ${this.preferredMode}`,
          `Phone: ${this.phone}`,
          `Custom request: ${this.customService || 'None'}`,
          this.query,
        ].join('\n'),
      })
      .subscribe({
        next: (request) => {
          this.serviceMessage.set(`Service request #${request.id} submitted.`);
          this.name = '';
          this.email = '';
          this.phone = '';
          this.productModel = '';
          this.preferredMode = 'store_visit';
          this.customService = '';
          this.query = '';
          this.submitting.set(false);
        },
        error: (error: unknown) => {
          this.serviceError.set(describeApiError(error, 'submit the service request'));
          this.submitting.set(false);
        },
      });
  }
}
