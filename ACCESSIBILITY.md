# Accessibility in Runloom

People should be able to build and operate workflows, read the documentation and explore the product website using a keyboard or assistive technology.

## Coverage and limitations

The product website’s browser suite checks the home page and expanded workflow JSON with axe and exercises desktop and mobile layouts. These checks cover selected website views. Compatibility across Runloom Studio workflows, screen readers and browser combinations requires separate testing. [Website browser tests](Website/e2e/website.spec.ts)

## Reporting a barrier

Use the [bug report form](https://github.com/itsneel/runloom/issues/new?template=bug_report.yml). Identify the page or Studio screen, the task you wanted to complete, and the point where you got stuck. For example, describe where keyboard focus went after closing a dialog and where you expected it to return. Include your browser, input method or assistive technology if you’re comfortable sharing it. A text description is sufficient.
