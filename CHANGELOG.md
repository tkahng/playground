# Changelog

## [1.1.0](https://github.com/tkahng/playground/compare/v1.0.2...v1.1.0) (2027-01-02)


### Features

* **admin:** add Stripe products/prices sync endpoint and UI ([#163](https://github.com/tkahng/playground/issues/163)) ([3e27503](https://github.com/tkahng/playground/commit/3e275034db748c4fef1ad6e7fe77a34e6fe0a7b5))
* **admin:** link to each page of a list ([#266](https://github.com/tkahng/playground/issues/266)) ([fb98641](https://github.com/tkahng/playground/commit/fb98641679c95b3354159b79fe12e4e247969a86))
* **auth:** set token lifetimes from the environment ([#248](https://github.com/tkahng/playground/issues/248)) ([6616b42](https://github.com/tkahng/playground/commit/6616b42eea62df7624147c382c7116c8c310a295))
* **friends:** add search-by-email form to friends page ([#180](https://github.com/tkahng/playground/issues/180)) ([34ed282](https://github.com/tkahng/playground/commit/34ed28227c431488bf7387a7919af7acbfd05130))
* **media:** single public R2 bucket with stable URLs for blog assets ([#175](https://github.com/tkahng/playground/issues/175)) ([6558443](https://github.com/tkahng/playground/commit/6558443851dd951e51d65143fd6e6c6e03e5ecb5))
* **rps:** enforce one active game per player ([#167](https://github.com/tkahng/playground/issues/167)) ([9701ab6](https://github.com/tkahng/playground/commit/9701ab675eab6af429ed9a93b22e82abf04e47be))
* **rps:** reduce house cooldown from 5m to 30s ([#185](https://github.com/tkahng/playground/issues/185)) ([8309501](https://github.com/tkahng/playground/commit/83095015798a5d3be00c5d2f0a7ff6e6eba8a84e))
* **stripe:** give one free trial per team creator ([#283](https://github.com/tkahng/playground/issues/283)) ([3ff5902](https://github.com/tkahng/playground/commit/3ff590279698fd321fa7ba88ac23a92f3a7079ae))
* **tasks:** add task comments with [@mention](https://github.com/mention) support ([#181](https://github.com/tkahng/playground/issues/181)) ([c00690a](https://github.com/tkahng/playground/commit/c00690a2c082a507da3661b8ecc6f40e2680b510))


### Bug Fixes

* **admin:** delete users and show correct numbers on the overview ([#262](https://github.com/tkahng/playground/issues/262)) ([9bacf25](https://github.com/tkahng/playground/commit/9bacf25a6e4eacac2bf0a265fd6ee98861c048c0))
* **admin:** let only the super user save their own profile ([#275](https://github.com/tkahng/playground/issues/275)) ([3e2657e](https://github.com/tkahng/playground/commit/3e2657ef76b81efe334237b491add336baee748b))
* **admin:** remove a permission from one user only ([#276](https://github.com/tkahng/playground/issues/276)) ([cf24ad6](https://github.com/tkahng/playground/commit/cf24ad689390048c81071dc911dbf001b2fda5bb))
* **api:** keep request values out of error logs ([#239](https://github.com/tkahng/playground/issues/239)) ([23a4d10](https://github.com/tkahng/playground/commit/23a4d10fd8c4298698cb4850b6b8aa354f271551))
* **api:** limit slow requests and add security headers ([#285](https://github.com/tkahng/playground/issues/285)) ([f3e93fa](https://github.com/tkahng/playground/commit/f3e93fa46d2ef26083a176ef73a2ce20a0ba591b))
* **auth:** check the password on every refused sign-in ([#288](https://github.com/tkahng/playground/issues/288)) ([2509311](https://github.com/tkahng/playground/commit/2509311f056ba578b685e41e469b94eff04208ee))
* **auth:** confirm account deletion and check password length ([#253](https://github.com/tkahng/playground/issues/253)) ([1206717](https://github.com/tkahng/playground/commit/1206717fefd9036b4c5061efc13266f5db5d0ebb))
* **auth:** correct password resets and sign-in during a password change ([#261](https://github.com/tkahng/playground/issues/261)) ([e425db0](https://github.com/tkahng/playground/commit/e425db093444705e71e42990ec8e730f3be8e692))
* **auth:** end the session on the server at sign-out ([#280](https://github.com/tkahng/playground/issues/280)) ([bf40dd6](https://github.com/tkahng/playground/commit/bf40dd6dfd29d25d20b305e91b49a9cf57f7db37))
* **auth:** ignore capital letters in emails ([#290](https://github.com/tkahng/playground/issues/290)) ([7b3e69c](https://github.com/tkahng/playground/commit/7b3e69cb807c4bff536c33667f84418ffe296c85))
* **auth:** keep only the current session after a password change ([#258](https://github.com/tkahng/playground/issues/258)) ([98d4637](https://github.com/tkahng/playground/commit/98d4637d41cda2e173885e5dd5d439eb4fd1323b))
* **auth:** keep people signed in and renew sessions in open tabs ([#249](https://github.com/tkahng/playground/issues/249)) ([ec34e9e](https://github.com/tkahng/playground/commit/ec34e9e76907c30d01cdaf392b2f36e406bb8c2c))
* **auth:** make token handling stricter ([#267](https://github.com/tkahng/playground/issues/267)) ([484594c](https://github.com/tkahng/playground/commit/484594c5c68605a965bc6e2df819d4085c818f14))
* **auth:** save only a hash of email codes and links ([#293](https://github.com/tkahng/playground/issues/293)) ([ac6a281](https://github.com/tkahng/playground/commit/ac6a281b52ffdc57586c9a843425aefa17b58cfc))
* **auth:** tie sessions to the user instead of the email ([#260](https://github.com/tkahng/playground/issues/260)) ([96e1d89](https://github.com/tkahng/playground/commit/96e1d8957389f1d300eadb66e018995502410b47))
* **config:** start without sign-in provider and AI settings ([#243](https://github.com/tkahng/playground/issues/243)) ([7b7a98d](https://github.com/tkahng/playground/commit/7b7a98db84689317942b6bc3292bee8e0cb580d9))
* create customers for seeded teams and return 404 for unknown notifications ([#244](https://github.com/tkahng/playground/issues/244)) ([190d796](https://github.com/tkahng/playground/commit/190d796c397a2aaa63308ea0a255a5be96d1ea66))
* **db:** decode enums per connection ([#220](https://github.com/tkahng/playground/issues/220)) ([c56e4af](https://github.com/tkahng/playground/commit/c56e4af172a7406833bae3ccb8e7d92039983ad8))
* **db:** make filters, deletes and errors safe ([#215](https://github.com/tkahng/playground/issues/215)) ([f4575e6](https://github.com/tkahng/playground/commit/f4575e66ccfafb704cd4d698dd9ead2dda0e8477))
* **games:** let the challenged player answer in the dialog ([#274](https://github.com/tkahng/playground/issues/274)) ([829457e](https://github.com/tkahng/playground/commit/829457eaa8503618b382c78e6b3774ca2fe32316))
* **games:** play one house game at a time and keep points up to date ([#291](https://github.com/tkahng/playground/issues/291)) ([94056d2](https://github.com/tkahng/playground/commit/94056d2515a2bbb9d733a4de951456d4646f1f52))
* **games:** say that a declined game was declined ([#271](https://github.com/tkahng/playground/issues/271)) ([1b1505d](https://github.com/tkahng/playground/commit/1b1505daf0e291e422b17a4d056e4e57534861d1))
* hide server error causes and log each failed request once ([#238](https://github.com/tkahng/playground/issues/238)) ([e96dd74](https://github.com/tkahng/playground/commit/e96dd749b09f2a711e9cb8cea7b795ab892d64d9))
* keep live updates working and give each rematch one result ([#264](https://github.com/tkahng/playground/issues/264)) ([30dc4c5](https://github.com/tkahng/playground/commit/30dc4c5664993c5963c42fd2754fdb60f26178d4))
* **mail:** use the SMTP settings and build the image with less cache ([#295](https://github.com/tkahng/playground/issues/295)) ([c032cff](https://github.com/tkahng/playground/commit/c032cff043562a8fd11d5f6e6adace8b52d1f62b))
* make Say hello work with a keyboard and limit the wait for Gemini ([#289](https://github.com/tkahng/playground/issues/289)) ([d051613](https://github.com/tkahng/playground/commit/d051613bbde00fe50cd2d1bc3dc5009d8a17a536))
* **media:** clean up upload files and limit request size ([#219](https://github.com/tkahng/playground/issues/219)) ([0d16a0d](https://github.com/tkahng/playground/commit/0d16a0d68e4cc2f3e0271ba1c57c1d2e9ebb7663))
* **media:** store uploads with their file type and warn on missing public URL ([#224](https://github.com/tkahng/playground/issues/224)) ([6d25a51](https://github.com/tkahng/playground/commit/6d25a51383aac5c23a3e2ba941659f4f5fbca36c))
* return a client error for expected failures ([#237](https://github.com/tkahng/playground/issues/237)) ([b7e2592](https://github.com/tkahng/playground/commit/b7e25922cf6f964a74571aa59576360e9be2550e))
* **say-hello:** find the right country and refuse impossible coordinates ([#286](https://github.com/tkahng/playground/issues/286)) ([52a2d21](https://github.com/tkahng/playground/commit/52a2d2196b10583c76edc0d01b7a5a816525d059))
* **say-hello:** leaderboard shows empty country name and zero counts ([#179](https://github.com/tkahng/playground/issues/179)) ([128a101](https://github.com/tkahng/playground/commit/128a1018462231769feaec99e8009185d9e7b214))
* **say-hello:** return only what the page shows in public stats ([#255](https://github.com/tkahng/playground/issues/255)) ([e10f021](https://github.com/tkahng/playground/commit/e10f021905c2c9c7ca3fd91940b71070af110e6f))
* **server:** finish open requests on stop and repeat game sweeps ([#252](https://github.com/tkahng/playground/issues/252)) ([8a307a9](https://github.com/tkahng/playground/commit/8a307a9c56a576c9cfd14571df6a126c72f62bbb))
* **stripe:** charge for plan upgrades at once and reuse portal settings ([#279](https://github.com/tkahng/playground/issues/279)) ([738cc25](https://github.com/tkahng/playground/commit/738cc2531e656428c294b7f53cf7a16daa758f46))
* **stripe:** correct seat counts, AI limits and cancelled plan notice ([#213](https://github.com/tkahng/playground/issues/213)) ([3635cbf](https://github.com/tkahng/playground/commit/3635cbfc4f28e9556b376f5beecc228ff4b13e04))
* **stripe:** create customers in a retried job ([#281](https://github.com/tkahng/playground/issues/281)) ([65d49ca](https://github.com/tkahng/playground/commit/65d49caefb394c4bb63b9ce76ecf8f840d30488b))
* **stripe:** deactivate products and prices deleted in Stripe ([#194](https://github.com/tkahng/playground/issues/194)) ([e7f5708](https://github.com/tkahng/playground/commit/e7f57086257772b0054d9950e14f2364ee50b92c))
* **stripe:** don't credit points to a deleted user ([#284](https://github.com/tkahng/playground/issues/284)) ([bbcd6f2](https://github.com/tkahng/playground/commit/bbcd6f299b5d80fc2f3c0f3a96a997a9476a527b))
* **stripe:** free seats of deleted accounts and remove personal billing ([#214](https://github.com/tkahng/playground/issues/214)) ([4b828c2](https://github.com/tkahng/playground/commit/4b828c260627667a3204b6d7d0dc8cbbee72005b))
* **stripe:** give the free trial to first-time customers ([#200](https://github.com/tkahng/playground/issues/200)) ([bbe6458](https://github.com/tkahng/playground/commit/bbe6458ae4e085a79be964f0a823fcf05b85c792))
* **stripe:** grant points once and only after payment ([#198](https://github.com/tkahng/playground/issues/198)) ([d4f7497](https://github.com/tkahng/playground/commit/d4f749770b8abb7a19df1f3132fb91a38cf9b87d))
* **stripe:** harden webhooks, seat billing and failed payments ([#208](https://github.com/tkahng/playground/issues/208)) ([d9fc85d](https://github.com/tkahng/playground/commit/d9fc85d50b20d1c4dcec226556e7ea120d1846e1))
* **stripe:** keep saved plans in step with Stripe ([#282](https://github.com/tkahng/playground/issues/282)) ([dec77cf](https://github.com/tkahng/playground/commit/dec77cfa516379656d17fe3f5e6557106aae9925))
* **stripe:** require billing access for team checkout and portal ([#197](https://github.com/tkahng/playground/issues/197)) ([a1b9760](https://github.com/tkahng/playground/commit/a1b9760957ae8f3d235a5992573ec487b490a601))
* **stripe:** skip plans without active prices in billing portal ([#195](https://github.com/tkahng/playground/issues/195)) ([7c96e52](https://github.com/tkahng/playground/commit/7c96e52c1bbacf2a103eabcddb6dcb804625747a))
* **stripe:** update customers when an email or name changes ([#294](https://github.com/tkahng/playground/issues/294)) ([d074490](https://github.com/tkahng/playground/commit/d074490ece4498920dbe8fb9a5dd6e4d975c71f1))
* **stripe:** update seats in a retried job ([#225](https://github.com/tkahng/playground/issues/225)) ([53decb9](https://github.com/tkahng/playground/commit/53decb9f129a97bd525d3b2c185a04dac60944cb))
* **stripe:** use the team's own billing owner for customer email ([#199](https://github.com/tkahng/playground/issues/199)) ([0f55935](https://github.com/tkahng/playground/commit/0f5593554a492c9b82b6e30d275fb8a6b9ddac68))
* **tasks:** correct board position and repeated due reminders ([#221](https://github.com/tkahng/playground/issues/221)) ([58600bd](https://github.com/tkahng/playground/commit/58600bd53b9dabe3f909024907d7ed3c6a48ec8e))
* **tasks:** keep columns on edit and fix comment authors and notifications ([#254](https://github.com/tkahng/playground/issues/254)) ([ff48a61](https://github.com/tkahng/playground/commit/ff48a615ebfb120a79256664cc9daabe8de09dda))
* **tasks:** save changes with their notifications and notify the right people once ([#263](https://github.com/tkahng/playground/issues/263)) ([1aa699b](https://github.com/tkahng/playground/commit/1aa699bb5aa9a4dc5a062f6d31a1baf29a0f39bb))
* **tasks:** send due messages a day ahead and delete old jobs ([#273](https://github.com/tkahng/playground/issues/273)) ([577f6e9](https://github.com/tkahng/playground/commit/577f6e93733586078fde34dc920f440ab4d4a67c))
* **teams:** correct small problems on the team pages ([#257](https://github.com/tkahng/playground/issues/257)) ([da90d2d](https://github.com/tkahng/playground/commit/da90d2de1e9889bcb5adf54bc3b66d4d02c95c90))
* **teams:** keep a billing owner on every team ([#202](https://github.com/tkahng/playground/issues/202)) ([476d8b5](https://github.com/tkahng/playground/commit/476d8b597fc8ea2e9abef4d984c5aa296f7be3bf))
* **team:** skip new-member announcement when the member was removed (TRK-155) ([#236](https://github.com/tkahng/playground/issues/236)) ([b6f017a](https://github.com/tkahng/playground/commit/b6f017af45825a8138631883248a9b5cc4e10523))
* **teams:** let each role use team projects ([#233](https://github.com/tkahng/playground/issues/233)) ([4a07f0e](https://github.com/tkahng/playground/commit/4a07f0e732680f3fc234bedc89f09d90a5483ad2))
* **teams:** notify whole teams and correct small API problems ([#259](https://github.com/tkahng/playground/issues/259)) ([4ee71e7](https://github.com/tkahng/playground/commit/4ee71e7188b6e0360edd596488dfe2054ec48b19))
* **teams:** settle billing when a team or user is deleted ([#269](https://github.com/tkahng/playground/issues/269)) ([46f46ed](https://github.com/tkahng/playground/commit/46f46eddaa2d64edfb5319821daceba85312f0ef))
* **test:** non-null assert result[0] in task-comment test ([#182](https://github.com/tkahng/playground/issues/182)) ([42ff574](https://github.com/tkahng/playground/commit/42ff5741504024fbe3cb486e8163babcd397a7df))
* tighten token, invitation and AI error handling ([#234](https://github.com/tkahng/playground/issues/234)) ([c6f57fd](https://github.com/tkahng/playground/commit/c6f57fd53e61f04840771acb34b5f74d50568347))
* **ui:** correct small display and refresh problems ([#242](https://github.com/tkahng/playground/issues/242)) ([91e4956](https://github.com/tkahng/playground/commit/91e4956e1c3258df21f3b13019d1ce8aa69ffb84))
* **ui:** follow account changes from other tabs ([#268](https://github.com/tkahng/playground/issues/268)) ([633840d](https://github.com/tkahng/playground/commit/633840d68d5354d9c5829635f4daa835be360644))
* **ui:** list user permissions and explain missing jobs ([#277](https://github.com/tkahng/playground/issues/277)) ([e8b1fc2](https://github.com/tkahng/playground/commit/e8b1fc2c4179e0206a436e6c210d78932caad9e0))
* **ui:** read list pages from the address correctly ([#265](https://github.com/tkahng/playground/issues/265)) ([6521363](https://github.com/tkahng/playground/commit/652136390a676697b807329be43b659ae562cd35))
* **ui:** resolve TanStack Router type errors breaking build ([#159](https://github.com/tkahng/playground/issues/159)) ([55121c2](https://github.com/tkahng/playground/commit/55121c27cbaca23a56be34266f979bca6792e02e))
* **ui:** return focus after dialogs and show hellos from unknown countries ([#292](https://github.com/tkahng/playground/issues/292)) ([d0b1f47](https://github.com/tkahng/playground/commit/d0b1f47e960241fcf080efe915f0f02ab9daa9ff))
* **ui:** return people to the right page after sign-in and checkout ([#245](https://github.com/tkahng/playground/issues/245)) ([ac32a15](https://github.com/tkahng/playground/commit/ac32a15117c49e5ffb3a3a33ac78a2b9bd36888c))
* **ui:** save user images and explain account changes ([#272](https://github.com/tkahng/playground/issues/272)) ([66d34b6](https://github.com/tkahng/playground/commit/66d34b6d1c91e8a4037d61cb92ae573ad04dbdcf))
* **ui:** show and save the real status of a job ([#278](https://github.com/tkahng/playground/issues/278)) ([4640289](https://github.com/tkahng/playground/commit/4640289aaa7a0016b3c417f3e87f1bccd628f901))
* validate admin list sorting and job attempts filter ([#217](https://github.com/tkahng/playground/issues/217)) ([20e7bc8](https://github.com/tkahng/playground/commit/20e7bc83082fa583df2105d7f87bad0ea127e06b))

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
