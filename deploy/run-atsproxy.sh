#!/bin/sh
exec /opt/sbin/atsproxy run --headless >> /opt/var/log/atsproxy.log 2>&1
