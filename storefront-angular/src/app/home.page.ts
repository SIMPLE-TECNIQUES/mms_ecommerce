import { CurrencyPipe } from '@angular/common';
import { Component, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { CommerceState } from './commerce-state.service';
import { ProductCartControl } from './product-cart-control';

@Component({
  imports: [CurrencyPipe, FormsModule, RouterLink, ProductCartControl],
  templateUrl: './home.page.html',
})
export class HomePage {
  readonly store = inject(CommerceState);
  readonly failedImageUrls = signal<ReadonlyMap<string, string>>(new Map());

  showImageFallback(productId: string, imageUrl: string): void {
    this.failedImageUrls.update((urls) => new Map(urls).set(productId, imageUrl));
  }
}
