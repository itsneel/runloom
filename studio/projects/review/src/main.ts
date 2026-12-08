import { bootstrapApplication } from "@angular/platform-browser";
import { ReviewDesk } from "./app/review-desk";
bootstrapApplication(ReviewDesk).catch(() => {
  document.body.textContent =
    "The review dashboard could not start. Reload the page to try again.";
});
