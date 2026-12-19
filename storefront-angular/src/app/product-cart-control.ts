import { Component, inject, input } from '@angular/core';
import { CommerceState, Product } from './commerce-state.service';

@Component({
  selector: 'mms-product-cart-control',
  host: { class: 'product-cart-control' },
  template: `
    @let item = product();
    @let quantity = store.cartQuantity(item.id);
    @if (quantity === 0) {
      <button
        class="cart-add"
        type="button"
        [disabled]="store.cartBusy() || item.stock <= 0"
        [attr.aria-label]="item.stock > 0 ? 'Add ' + item.name + ' to cart' : null"
        (click)="store.setCartQuantity(item, 1)"
      >
        {{ item.stock > 0 ? 'Add to cart' : 'Out of stock' }}
      </button>
    } @else {
      <div class="cart-stepper" role="group" [attr.aria-label]="'Cart quantity for ' + item.name">
        <button
          type="button"
          [disabled]="store.cartBusy()"
          [attr.aria-label]="quantity === 1 ? 'Remove ' + item.name : 'Decrease quantity of ' + item.name"
          (click)="store.setCartQuantity(item, quantity - 1)"
        >
          @if (quantity === 1) {
            <span class="cart-remove-icon" aria-hidden="true"></span>
          } @else {
            <span aria-hidden="true">−</span>
          }
        </button>
        <span class="cart-stepper-count" aria-live="polite">{{ quantity }} in cart</span>
        <button
          type="button"
          [disabled]="store.cartBusy() || quantity >= item.stock"
          [attr.aria-label]="'Increase quantity of ' + item.name"
          (click)="store.setCartQuantity(item, quantity + 1)"
        >
          <span aria-hidden="true">+</span>
        </button>
      </div>
    }
  `,
})
export class ProductCartControl {
  readonly product = input.required<Product>();
  readonly store = inject(CommerceState);
}
