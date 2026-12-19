import { NgTemplateOutlet } from '@angular/common';
import { Component, inject, input, output } from '@angular/core';
import { ControlContainer, FormsModule } from '@angular/forms';
import { CheckoutDraft } from './checkout-details';

@Component({
  selector: 'mms-checkout-fields',
  imports: [FormsModule, NgTemplateOutlet],
  viewProviders: [
    { provide: ControlContainer, useFactory: () => inject(ControlContainer, { skipSelf: true }) },
  ],
  templateUrl: './checkout-fields.html',
  styleUrl: './checkout-fields.css',
})
export class CheckoutFields {
  readonly draft = input.required<CheckoutDraft>();
  readonly modeChange = output<void>();
  readonly mobilePattern = /^(?:\+91[ -]?)?[6-9](?:[ -]?[0-9]){9}$/;
  readonly gstinPattern = /^[0-9]{2}[a-zA-Z]{5}[0-9]{4}[a-zA-Z][1-9a-zA-Z][zZ][0-9a-zA-Z]$/;
}
