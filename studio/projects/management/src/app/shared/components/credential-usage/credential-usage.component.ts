import { Component, Input } from '@angular/core';

export interface CredentialUsage {
  used: number;
  limit: number;
}

@Component({
  selector: 'runloom-credential-usage',
  templateUrl: './credential-usage.component.html',
  styleUrl: './credential-usage.component.scss',
})
export class CredentialUsageComponent {
  @Input() public usage?: CredentialUsage;
  @Input() public label = '';
}
