title: RouteListToTesla
type: Fleet Automation
year: 2025
technologies: Java 25, Spring Boot 4.1.1, Tesseract, PaddleOCR, EasyOCR, Google Maps Geocoding, TAP, Maven

# RouteListToTesla

## Reviewed Screenshot OCR to Tesla Waypoints

RouteListToTesla turns ordered route-sheet screenshots into reviewed Tesla routes. Tesseract, PaddleOCR, and EasyOCR independently read each image; the service produces a majority transcription with literal alternatives for review before geocoding and sending waypoints.

## Current Workflow
1. Sign in through TAP and approve RouteList access.
2. Select an authorized vehicle and set a default state only when screenshots omit it.
3. Choose and order route screenshots, then review and correct OCR candidates.
4. Send route groups of up to eight waypoints; automatic navigation is optional.

TAP manages identity, the `routelist` entitlement, and per-subject vehicle grants. The hosted interface is available at [TeslaRouter](https://teslarouter.javadevjt.tech). The production container uses a stripped Java 25 runtime and runs as a non-root user.

## Status
- **State:** Hosted application with a public source repository.
- **Role:** Full-stack design and implementation, including multi-engine OCR, route review, geocoding, and Tesla navigation.

[GitHub](https://github.com/javaDevJT/RouteListToTesla)
