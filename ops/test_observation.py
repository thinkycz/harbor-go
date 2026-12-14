import sqlite3
import json
import unittest
import observation as o


class Observation(unittest.TestCase):
    def setUp(self):
        self.db = sqlite3.connect(':memory:')
        self.addCleanup(self.db.close)
        self.db.executescript('CREATE TABLE samples(at INTEGER PRIMARY KEY,metrics TEXT,routes TEXT); CREATE TABLE incidents(at,failures);')
        self.now=2000000000
        self.config=dict(routes={'https://app.test':200},renewals=['app.test'],mode='local',services=['certbot.timer'],
                         schedulers={},workers=[],observationEnabled=True)
        self.report=dict(history=[[self.now]],since=self.now-o.WEEK,observing=True,mode='local',timerCovered=True,
                         failures=[],workerNames=[],schedulerNames=[],serviceNames=['certbot.timer'],renewalHosts=['app.test'])
        for t in range(self.report['since'],self.now+1,300):
            self.db.execute('INSERT INTO samples VALUES(?,?,?)',(t,json.dumps([t,50,45,0,20,1]),'{"https://app.test":[1,20]}'))

    def run_check(self):
        return o.window(self.db,self.report,self.config,self.now)

    def test_exact_week_and_gap(self):
        self.assertTrue(self.run_check()['complete'])
        self.db.execute('DELETE FROM samples WHERE at BETWEEN ? AND ?',(self.now-1200,self.now-600))
        with self.assertRaises(ValueError):
            self.run_check()

    def test_failed_scope_and_reset(self):
        self.report['since']+=300
        self.assertFalse(self.run_check()['complete'])
        self.db.execute("UPDATE samples SET routes='{}' WHERE at=?",(self.now,))
        with self.assertRaises(ValueError):
            self.run_check()

    def test_no_credit_for_activation(self):
        p=dict(dates=['notBefore=Nov  1 00:00:00 2026 GMT','notAfter=Feb  1 00:00:00 2027 GMT'],
               at='2026-12-01T00:00:00+00:00',previous='a'*64,replacement='b'*64,invocation='a'*32,reload=True,served=True)
        record=dict(scheduled=p,verified=p['at'],failure='',fingerprint=p['replacement'])
        self.assertTrue(o.rotation(record,1797000000))
        for key,value in [('served',False),('reload',False),('invocation',''),('previous','b'*64)]:
            self.assertFalse(o.rotation(dict(record,scheduled=dict(p,**{key:value})),1797000000))
