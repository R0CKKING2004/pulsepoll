"""Run against a local test database. Creates an account and a closed poll."""
import os
import secrets
from playwright.sync_api import sync_playwright

base = 'http://127.0.0.1:8080'
with sync_playwright() as p:
    browser = p.chromium.launch(executable_path=os.getenv('CHROME_PATH'))
    owner, guest = browser.new_page(), browser.new_page()
    owner.set_default_timeout(6000)
    guest.set_default_timeout(6000)
    owner.goto(base)
    owner.fill('[name=username]', 'test_' + secrets.token_hex(5))
    owner.fill('[name=password]', secrets.token_hex(10))
    owner.click('text=Sign up')
    owner.fill('[name=question]', 'Choose a day')
    owner.locator('[name=option]').first.fill('Monday')
    owner.locator('[name=option]').last.fill('Friday')
    owner.click('text=Create poll')
    owner.wait_for_url('**/p/*')
    owner.wait_for_selector('text=● LIVE')
    guest.goto(owner.url)
    guest.click('button.option:has-text("Friday")')
    owner.wait_for_selector('text=1 · 100%')
    print('PASS signup, create, share, live vote')
    url = base + '/api/polls/' + owner.url.split('/')[-1]
    def post(page, action):
        return page.request.post(url + '/' + action, headers={'X-Pulse':'1'}, data={'choice':0}).status
    assert post(guest, 'vote') == 409
    assert post(guest, 'close') == 401
    owner.on('dialog', lambda d: d.accept())
    owner.click('text=Close poll')
    guest.wait_for_selector('text=Voting has ended')
    assert post(owner, 'vote') == 409
    print('PASS duplicate rejection, guest permissions, live close, late vote rejection')
    browser.close()
