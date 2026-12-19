# Changelog

## [1.1.0](https://github.com/tkahng/playground/compare/v1.0.2...v1.1.0) (2026-12-19)


### Features

* **admin:** add Stripe products/prices sync endpoint and UI ([#163](https://github.com/tkahng/playground/issues/163)) ([3e27503](https://github.com/tkahng/playground/commit/3e275034db748c4fef1ad6e7fe77a34e6fe0a7b5))
* **friends:** add search-by-email form to friends page ([#180](https://github.com/tkahng/playground/issues/180)) ([34ed282](https://github.com/tkahng/playground/commit/34ed28227c431488bf7387a7919af7acbfd05130))
* **media:** single public R2 bucket with stable URLs for blog assets ([#175](https://github.com/tkahng/playground/issues/175)) ([6558443](https://github.com/tkahng/playground/commit/6558443851dd951e51d65143fd6e6c6e03e5ecb5))
* **rps:** enforce one active game per player ([#167](https://github.com/tkahng/playground/issues/167)) ([9701ab6](https://github.com/tkahng/playground/commit/9701ab675eab6af429ed9a93b22e82abf04e47be))
* **rps:** reduce house cooldown from 5m to 30s ([#185](https://github.com/tkahng/playground/issues/185)) ([8309501](https://github.com/tkahng/playground/commit/83095015798a5d3be00c5d2f0a7ff6e6eba8a84e))
* **tasks:** add task comments with [@mention](https://github.com/mention) support ([#181](https://github.com/tkahng/playground/issues/181)) ([c00690a](https://github.com/tkahng/playground/commit/c00690a2c082a507da3661b8ecc6f40e2680b510))


### Bug Fixes

* **say-hello:** leaderboard shows empty country name and zero counts ([#179](https://github.com/tkahng/playground/issues/179)) ([128a101](https://github.com/tkahng/playground/commit/128a1018462231769feaec99e8009185d9e7b214))
* **stripe:** correct seat counts, AI limits and cancelled plan notice ([#213](https://github.com/tkahng/playground/issues/213)) ([3635cbf](https://github.com/tkahng/playground/commit/3635cbfc4f28e9556b376f5beecc228ff4b13e04))
* **stripe:** deactivate products and prices deleted in Stripe ([#194](https://github.com/tkahng/playground/issues/194)) ([e7f5708](https://github.com/tkahng/playground/commit/e7f57086257772b0054d9950e14f2364ee50b92c))
* **stripe:** give the free trial to first-time customers ([#200](https://github.com/tkahng/playground/issues/200)) ([bbe6458](https://github.com/tkahng/playground/commit/bbe6458ae4e085a79be964f0a823fcf05b85c792))
* **stripe:** grant points once and only after payment ([#198](https://github.com/tkahng/playground/issues/198)) ([d4f7497](https://github.com/tkahng/playground/commit/d4f749770b8abb7a19df1f3132fb91a38cf9b87d))
* **stripe:** harden webhooks, seat billing and failed payments ([#208](https://github.com/tkahng/playground/issues/208)) ([d9fc85d](https://github.com/tkahng/playground/commit/d9fc85d50b20d1c4dcec226556e7ea120d1846e1))
* **stripe:** require billing access for team checkout and portal ([#197](https://github.com/tkahng/playground/issues/197)) ([a1b9760](https://github.com/tkahng/playground/commit/a1b9760957ae8f3d235a5992573ec487b490a601))
* **stripe:** skip plans without active prices in billing portal ([#195](https://github.com/tkahng/playground/issues/195)) ([7c96e52](https://github.com/tkahng/playground/commit/7c96e52c1bbacf2a103eabcddb6dcb804625747a))
* **stripe:** use the team's own billing owner for customer email ([#199](https://github.com/tkahng/playground/issues/199)) ([0f55935](https://github.com/tkahng/playground/commit/0f5593554a492c9b82b6e30d275fb8a6b9ddac68))
* **teams:** keep a billing owner on every team ([#202](https://github.com/tkahng/playground/issues/202)) ([476d8b5](https://github.com/tkahng/playground/commit/476d8b597fc8ea2e9abef4d984c5aa296f7be3bf))
* **test:** non-null assert result[0] in task-comment test ([#182](https://github.com/tkahng/playground/issues/182)) ([42ff574](https://github.com/tkahng/playground/commit/42ff5741504024fbe3cb486e8163babcd397a7df))
* **ui:** resolve TanStack Router type errors breaking build ([#159](https://github.com/tkahng/playground/issues/159)) ([55121c2](https://github.com/tkahng/playground/commit/55121c27cbaca23a56be34266f979bca6792e02e))

## [1.0.2](https://github.com/tkahng/playground/compare/v1.0.1...v1.0.2) (2026-05-08)


### Bug Fixes

* change grafana host port to 3001 to avoid port conflict ([#155](https://github.com/tkahng/playground/issues/155)) ([54155bf](https://github.com/tkahng/playground/commit/54155bf6de187703f99f124bff2caa22cfd7e5dc))

## [1.0.1](https://github.com/tkahng/playground/compare/v1.0.0...v1.0.1) (2026-05-01)


### Bug Fixes

* fix production.yml ([2665ee0](https://github.com/tkahng/playground/commit/2665ee0aef862176dfdb7f8ad09f3501af82b75d))

## 1.0.0 (2026-01-20)


### Features

* add release-please.yml ([#114](https://github.com/tkahng/playground/issues/114)) ([4c1d202](https://github.com/tkahng/playground/commit/4c1d202f31caff26ede564aea2243b4c000f87c3))
* **ui:** move projects list to team dashboard ([#118](https://github.com/tkahng/playground/issues/118)) ([afdeb01](https://github.com/tkahng/playground/commit/afdeb01c50ac6f1c35b71a531b8b14de6380f3af))
* **ui:** redesign project creation dialog and make landing nav responsive ([#116](https://github.com/tkahng/playground/issues/116)) ([aff3acc](https://github.com/tkahng/playground/commit/aff3accdaf9fe4cefd410953f4fc90d1c50cf932))
* **ui:** remove avatar image and use fallback ([#119](https://github.com/tkahng/playground/issues/119)) ([7a110c6](https://github.com/tkahng/playground/commit/7a110c64cb9f36f54987e4b744d26fe410e8d4d9))
* **ui:** remove team dashboard tips ([#123](https://github.com/tkahng/playground/issues/123)) ([59e2f9d](https://github.com/tkahng/playground/commit/59e2f9d83aa44d8f272ce8194e05bf34ac1dc83b))
* **ui:** update react-router to 7.12.0 ([#115](https://github.com/tkahng/playground/issues/115)) ([1a46686](https://github.com/tkahng/playground/commit/1a46686aea8e2ef690a064cafe6294f001f862d7))
* **ui:** verify-email submit on otp complete ([#122](https://github.com/tkahng/playground/issues/122)) ([945ce33](https://github.com/tkahng/playground/commit/945ce33951dd211f047fc01ea6eac988703e1450))


### Bug Fixes

* **ui:** fix back to project list link ([#126](https://github.com/tkahng/playground/issues/126)) ([e57121a](https://github.com/tkahng/playground/commit/e57121a0498ac6402a78109def1dbb6f655f0d13))
* **ui:** fix back to project list link ([#126](https://github.com/tkahng/playground/issues/126)) ([0ecae51](https://github.com/tkahng/playground/commit/0ecae51ace1df70a76e31068326d9d96c6a61e9b))
* **ui:** nav auth button spacing and mobile nav sheet fix ([#121](https://github.com/tkahng/playground/issues/121)) ([33a7e3a](https://github.com/tkahng/playground/commit/33a7e3a672c7f09f5c9422d1d89d195250eba709))
